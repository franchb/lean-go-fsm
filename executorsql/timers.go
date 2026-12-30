package executorsql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/franchb/lean-go-fsm/deadline"
	"github.com/franchb/lean-go-fsm/gotable"
)

// Once a workflow has clocks, no command may change the run without them.
// Called under the same lock as the receipt lookup, before any local effects.
func checkTimedModel(ctx context.Context, tx *sql.Tx, workflow, model string) error {
	var saved string
	err := tx.QueryRowContext(ctx, "SELECT model FROM fsm_executor_clocks WHERE workflow=$1", workflow).Scan(&saved)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if saved != model {
		return ErrTimedChart
	}
	return nil
}

// Flipping the sign bit preserves unsigned tick order in SQL's signed BIGINT.
const signBit uint64 = 1 << 63

func sqlTick(n uint64) int64 { return int64(n ^ signBit) }

func (t *TimedStore) save(ctx context.Context, tx *sql.Tx, w string, revision uint64, chart *gotable.TimedChart) error {
	raw, err := chart.Checkpoint()
	if err != nil {
		return err
	}
	if revision == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO fsm_executor_clocks(workflow,model,revision,snapshot)
			VALUES($1,$2,0,$3)`, w, t.model, raw)
	} else {
		err = oneRow(tx.ExecContext(ctx, `UPDATE fsm_executor_clocks SET revision=$1,snapshot=$2
		    WHERE workflow=$3 AND revision=$4`, revision, raw, w, revision-1))
	}
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM fsm_executor_due WHERE workflow=$1", w); err != nil {
		return err
	}
	for event, label := range t.timeouts {
		token, due, active := chart.Pending(label)
		if !active {
			continue
		}
		data, err := json.Marshal(token)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO fsm_executor_due(workflow,event,due,token)
			VALUES($1,$2,$3,$4)`, w, event, sqlTick(due), data); err != nil {
			return err
		}
	}
	return nil
}

func (t *TimedStore) restore(ctx context.Context, tx *sql.Tx, w, state string, revision uint64) (*gotable.TimedChart, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, `SELECT snapshot FROM fsm_executor_clocks
		WHERE workflow=$1 AND model=$2 AND revision=$3`, w, t.model, revision).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTimedChart
	}
	if err != nil {
		return nil, err
	}
	chart, err := gotable.RestoreTimedChart(t.doc, w, raw)
	if err != nil {
		return nil, err
	}
	if t.stateName(chart.State()) != state {
		return nil, ErrTimedChart
	}
	return chart, nil
}

// Timeout identifies a single activation. Event is a qualified constructor.
// Preserve this entire value when scheduling or retrying a callback.
type Timeout struct {
	Workflow, Event string
	Token           deadline.Token
	Due             uint64
}

const timeoutPrefix = "executor/timeout/v1/"

// Operation is stable across workers, delayed attempts and uncertain commits.
// The token's owner already binds the chart, workflow and concrete timeout.
func (d Timeout) Operation() string {
	raw, _ := json.Marshal(d.Token)
	return fmt.Sprintf("%s%x", timeoutPrefix, sha256.Sum256(raw))
}

// Due returns up to limit activations due through now, earliest first.
// Discovery is advisory. Deliver rechecks under the workflow lock.
func (t *TimedStore) Due(ctx context.Context, now uint64, limit int) ([]Timeout, error) {
	if limit <= 0 {
		return nil, errors.New("executorsql: expected a positive deadline limit")
	}
	rows, err := t.store.db.QueryContext(ctx, `SELECT d.workflow,d.event,d.due,d.token
	    FROM fsm_executor_due d JOIN fsm_executor_clocks c ON c.workflow=d.workflow
	    WHERE d.due<=$1 AND c.model=$2 ORDER BY d.due,d.workflow,d.event LIMIT $3`,
		sqlTick(now), t.model, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Timeout
	for rows.Next() {
		var d Timeout
		var due int64
		var raw []byte
		if err := rows.Scan(&d.Workflow, &d.Event, &due, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &d.Token); err != nil {
			return nil, err
		}
		d.Due = uint64(due) ^ signBit
		result = append(result, d)
	}
	return result, rows.Err()
}

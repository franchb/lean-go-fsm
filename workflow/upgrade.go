package workflow

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

// UpgradePlan names a deterministic snapshot conversion. Check must validate
// the old and new snapshots together. Outstanding inputs (including timers)
// and effects require explicit approval by the corresponding validator.
// Callbacks run under the writer lock and must be pure.
type UpgradePlan struct {
	Name        string
	Convert     func([]byte) ([]byte, error)
	Check       func(before, after []byte) error
	CheckInput  func(string) error
	CheckEffect func(Effect) error
}

var (
	ErrStaleUpgrade = errors.New("workflow upgrade is stale or already applied")
	ErrIncompatible = errors.New("incompatible workflow upgrade")
)

func (p UpgradePlan) convert(raw []byte) ([]byte, error) {
	if strings.TrimSpace(p.Name) == "" || p.Convert == nil || p.Check == nil {
		return nil, fmt.Errorf("%w: missing upgrade name, converter or check", ErrIncompatible)
	}
	next, err := p.Convert(bytes.Clone(raw))
	if err != nil {
		return nil, fmt.Errorf("%w: convert: %w", ErrIncompatible, err)
	}
	if next == nil || bytes.Equal(next, raw) {
		return nil, fmt.Errorf("%w: missing or unchanged snapshot", ErrIncompatible)
	}
	if err := p.Check(bytes.Clone(raw), bytes.Clone(next)); err != nil {
		return nil, fmt.Errorf("%w: snapshot: %w", ErrIncompatible, err)
	}
	return next, nil
}

func (p UpgradePlan) checkPending(ctx context.Context, tx *sql.Tx, q turn.Queue, run string) error {
	inputs := "SELECT input FROM command_admissions WHERE upload_id=$1 AND pending=1"
	effects := "SELECT kind,payload FROM outbox WHERE upload_id=$1"
	if q == turn.Postgres {
		inputs = "SELECT input FROM fsm_commands WHERE run=$1 AND version IS NULL"
		effects = "SELECT kind,payload FROM fsm_effects WHERE run=$1"
	}
	inputs += " UNION ALL SELECT input FROM fsm_timers WHERE run=$1"
	if err := checkRows(ctx, tx, inputs, run, func(row *sql.Rows) error {
		var in string
		if err := row.Scan(&in); err != nil {
			return err
		}
		if p.CheckInput == nil {
			return fmt.Errorf("%w: unchecked pending input", ErrIncompatible)
		}
		if err := p.CheckInput(in); err != nil {
			return fmt.Errorf("%w: pending input: %w", ErrIncompatible, err)
		}
		return nil
	}); err != nil {
		return err
	}
	return checkRows(ctx, tx, effects, run, func(row *sql.Rows) error {
		var e Effect
		if err := row.Scan(&e.Kind, &e.Payload); err != nil {
			return err
		}
		if p.CheckEffect == nil {
			return fmt.Errorf("%w: unchecked pending effect", ErrIncompatible)
		}
		if err := p.CheckEffect(e); err != nil {
			return fmt.Errorf("%w: pending effect: %w", ErrIncompatible, err)
		}
		return nil
	})
}

func checkRows(ctx context.Context, tx *sql.Tx, query, run string, check func(*sql.Rows) error) error {
	rows, err := tx.QueryContext(ctx, query, run)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := check(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// UpgradeRun replaces only the snapshot and appends a replay boundary. Use
// the version and exact bytes returned by Load. Command versions, original
// receipts, queued work, timers and effect lease identities are preserved.
func UpgradeRun(ctx context.Context, s Store, run string, version int64, expected []byte, plan UpgradePlan) error {
	db, q, err := database(s)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	query := "SELECT version,snapshot FROM fsm_runs WHERE id=$1"
	if q == turn.Postgres {
		query += " FOR UPDATE"
	}
	var v int64
	var raw []byte
	if err := tx.QueryRowContext(ctx, query, run).Scan(&v, &raw); err != nil {
		return err
	}
	if v != version || !bytes.Equal(raw, expected) {
		return ErrStaleUpgrade
	}
	var applied bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM fsm_upgrades WHERE run=$1 AND name=$2)", run, plan.Name).Scan(&applied); err != nil {
		return err
	}
	if applied {
		return ErrStaleUpgrade
	}
	next, err := plan.convert(raw)
	if err != nil {
		return err
	}
	if err := plan.checkPending(ctx, tx, q, run); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO fsm_upgrades(run,ordinal,version,name,prior,revised)
		SELECT $1,COALESCE(MAX(ordinal),0)+1,$2,$3,$4,$5 FROM fsm_upgrades WHERE run=$1`, run, v, plan.Name, raw, next); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, "UPDATE fsm_runs SET snapshot=$1 WHERE id=$2", next, run)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStaleUpgrade
	}
	return tx.Commit()
}

package executorsql_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/franchb/lean-go-fsm/executorsql"
)

func TestOnlyAuthorizedRejectionsPersist(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	s, err := executorsql.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Create(ctx, "w", "pending"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TABLE effects(value INTEGER)"); err != nil {
		t.Fatal(err)
	}
	q := executorsql.Request{Workflow: "w", Operation: "op", Event: "ack", Input: []byte("x")}
	var stageErr error
	decline := func(tx *sql.Tx, _ string, _ uint64) (executorsql.Proposal, error) {
		// Even an adapter that writes before finding a refusal cannot leak a local effect.
		if _, err := tx.Exec("INSERT INTO effects VALUES(1)"); err != nil {
			t.Fatal(err)
		}
		return executorsql.Proposal{}, stageErr
	}
	reason := ""
	policy := func(q executorsql.Request, state string, rev uint64) string {
		if string(q.Input) != "x" || state != "pending" || rev != 0 {
			t.Fatal(q, state, rev)
		}
		return reason
	}
	if out, err := s.ExecuteWithPolicy(ctx, q, decline, policy); err != nil || out.Rejection != nil {
		t.Fatal(out, err)
	}
	reason = "out-of-sequence"
	stageErr = errors.New("failed handler")
	if _, err = s.ExecuteWithPolicy(ctx, q, decline, policy); !errors.Is(err, stageErr) {
		t.Fatal(err)
	}
	stageErr = nil
	if _, err = s.Outcomes(ctx, policy)("w", "op"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = db.Exec("CREATE TRIGGER stop BEFORE INSERT ON fsm_executor_rejections BEGIN SELECT RAISE(ABORT,'failed save'); END;"); err != nil {
		t.Fatal(err)
	}
	if p, err := s.ExecuteWithPolicy(ctx, q, decline, policy); err == nil || p.Rejection != nil {
		t.Fatal(p, err)
	}
	if _, err = db.Exec("DROP TRIGGER stop"); err != nil {
		t.Fatal(err)
	}
	out, err := s.ExecuteWithPolicy(ctx, q, decline, policy)
	if err != nil || out.Replay || out.Rejection == nil || out.Rejection.Reason != reason {
		t.Fatal(out, err)
	}
	var writes int
	if err = db.QueryRow("SELECT count(*) FROM effects").Scan(&writes); err != nil || writes != 0 {
		t.Fatal(writes, err)
	}
	reason = "changed"
	if _, err = s.Outcomes(ctx, policy)("w", "op"); !errors.Is(err, executorsql.ErrUnauthorized) {
		t.Fatal(err)
	}
}

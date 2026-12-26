package executor_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

// BEGIN IMMEDIATE serializes the lookup and write. Absence is conclusive
// only once the prior attempt has finished and we can consult this store.
func reconcile(t *testing.T, db *sql.DB, q m.CommandRequest, authoritative bool, finish func(*sql.Tx) error) (m.CommandProposal, error) {
	t.Helper()
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	s, err := readState(tx)
	if err != nil {
		t.Fatal(err)
	}
	var revision uint64
	if err := tx.QueryRow("SELECT revision FROM subscription").Scan(&revision); err != nil {
		t.Fatal(err)
	}
	var evidence m.CommandEvidence
	if authoritative {
		var raw []byte
		row := tx.QueryRow("SELECT receipt FROM commands WHERE workflow=? AND operation=?", q.Workflow, q.Operation)
		switch err := row.Scan(&raw); err {
		case sql.ErrNoRows:
			evidence.CanStage = true
		case nil:
			if err := json.Unmarshal(raw, &evidence.Recorded); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatal(err)
		}
	}
	c := command{db: db, id: q.Operation, attempts: [][]fsmtest.ExecutionStep{nil}}
	p, err := m.StageCommand(ctx, q, evidence, s, revision+1, local{&c, tx})
	if !evidence.CanStage || err != nil || p.Receipt == nil {
		if c.calls != 0 || p.Plan != nil || (err != nil && p.Receipt != nil) {
			t.Fatalf("unexpected work: %d calls, proposal %+v, error %v", c.calls, p, err)
		}
		return p, err
	}
	if p.Plan == nil {
		t.Fatal("fresh bulk receipt without plan")
	}
	raw, err := json.Marshal(p.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("INSERT INTO commands VALUES(?,?,?)", q.Workflow, q.Operation, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("UPDATE subscription SET state=?,revision=?,plan=?",
		p.Receipt.State, p.Receipt.Revision, planBytes(t, p.Plan)); err != nil {
		t.Fatal(err)
	}
	if err := finish(tx); err != nil {
		return m.CommandProposal{}, err
	}
	return p, nil
}

func TestLostCommitReply(t *testing.T) {
	const action = "GoCancellation.Action."
	want := m.CommandReceipt{
		Workflow: "sub", Operation: "bulk", Input: []byte("owner=alice"), Event: m.EventBulk().String(),
		Before: active.state, State: cancelling(0).state, Revision: 1, ExternalCount: 2,
		Actions: []string{action + "SuspendAccess", action + "RemoveShares", action + "RemoveShares",
			action + "RecordCancellation", action + "NotifyProvider", action + "NotifyOwner"},
	}
	for _, tc := range []struct {
		name          string
		end           func(*sql.Tx) error
		before, fresh int
	}{
		{"committed", (*sql.Tx).Commit, 0, 0},
		{"rolled back", (*sql.Tx).Rollback, -1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "receipt.db") + "?_txlock=immediate&_busy_timeout=5000"
			db := setupReceipts(t, path)
			q := m.CommandRequest{Workflow: "sub", Operation: "bulk", Event: m.EventBulk(), Input: []byte("owner=alice")}
			p, err := reconcile(t, db, q, true, func(tx *sql.Tx) error {
				if err := tc.end(tx); err != nil {
					t.Fatal(err)
				}
				return errLost
			})
			if !errors.Is(err, errLost) || p.Receipt != nil || p.Plan != nil {
				t.Fatalf("lost response returned %+v, %v", p, err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db = openStore(t, path)
			if _, err := reconcile(t, db, q, false, (*sql.Tx).Commit); !errors.Is(err, m.ErrUnresolved) {
				t.Fatalf("without command evidence: %v", err)
			}
			checkBulk(t, db, tc.before, 0)

			var staged [2]int
			t.Run("reconcilers", func(t *testing.T) {
				for i, name := range []string{"first", "second"} {
					conn := openStore(t, path)
					if err := conn.Ping(); err != nil {
						t.Fatal(err)
					}
					t.Run(name, func(t *testing.T) {
						t.Parallel()
						p, err := reconcile(t, conn, q, true, (*sql.Tx).Commit)
						if err != nil || !reflect.DeepEqual(p.Receipt, &want) {
							t.Fatalf("receipt %+v, want %+v: %v", p.Receipt, want, err)
						}
						if p.Plan != nil {
							staged[i]++
						}
					})
				}
			})
			if n := staged[0] + staged[1]; n != tc.fresh {
				t.Fatalf("reconcilers staged %d plans, want %d", n, tc.fresh)
			}
			otherEvent, otherInput := q, q
			otherEvent.Event = m.EventAck()
			otherInput.Input = []byte("owner=bob")
			for _, changed := range []m.CommandRequest{otherEvent, otherInput} {
				if _, err := reconcile(t, db, changed, true, (*sql.Tx).Commit); !errors.Is(err, m.ErrCommandConflict) {
					t.Fatalf("changed command %+v: %v", changed, err)
				}
			}
			var revision, receipts int
			err = db.QueryRow("SELECT revision,(SELECT count(*) FROM commands) FROM subscription").Scan(&revision, &receipts)
			if err != nil || revision != 1 || receipts != 1 {
				t.Fatalf("revision %d, receipts %d: %v", revision, receipts, err)
			}
			checkBulk(t, db, 0, 0)
		})
	}
}

func setupReceipts(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := setup(t, path)
	if _, err := db.Exec(`ALTER TABLE subscription ADD COLUMN plan BLOB;
				ALTER TABLE subscription ADD COLUMN revision INTEGER NOT NULL DEFAULT 0;
				CREATE TABLE commands(workflow TEXT, operation TEXT, receipt BLOB NOT NULL,
					PRIMARY KEY(workflow,operation))`); err != nil {
		t.Fatal(err)
	}
	return db
}

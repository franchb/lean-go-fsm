// Package recovery_test exercises the public SDK with storage and transactions
// owned by the consumer. No workflow engine is involved.
package recovery_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest"
	_ "github.com/mattn/go-sqlite3"
)

func openDB(path string) (*sql.DB, error) {
	file := url.URL{Scheme: "file", Path: filepath.ToSlash(path), RawQuery: "_txlock=immediate&_busy_timeout=5000&_synchronous=FULL"}
	return sql.Open("sqlite3", file.String())
}

type orders struct {
	db     *sql.DB
	policy fsmtest.RevisionPolicy
	bug    string
}

func (s *orders) observe() (fsmtest.RevisionSnapshot[string], error) {
	var snap fsmtest.RevisionSnapshot[string]
	var version int
	var actions, commits []byte
	err := s.db.QueryRow(`SELECT state, version,
		(SELECT json_group_array(action ORDER BY rowid) FROM log),
		(SELECT json_group_array(id ORDER BY rowid) FROM receipts)
		FROM orders`).Scan(&snap.State, &version, &actions, &commits)
	if err != nil {
		return snap, err
	}
	snap.Revision = fmt.Sprintf("order-v%d", version)
	if err := json.Unmarshal(actions, &snap.Actions); err != nil {
		return snap, err
	}
	err = json.Unmarshal(commits, &snap.Commits)
	return snap, err
}

func (s *orders) send(id, event, expected string) (fsmtest.RevisionReply, error) {
	var r fsmtest.RevisionReply
	tx, err := s.db.Begin()
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	var state string
	var version int
	if err := tx.QueryRow("SELECT state, version FROM orders").Scan(&state, &version); err != nil {
		return r, err
	}
	stale := expected != fmt.Sprintf("order-v%d", version)
	if !stale || s.policy == fsmtest.ReceiptFirst {
		err := tx.QueryRow("SELECT reply FROM receipts WHERE id=? AND event=?", id, event).Scan(&r.Reply)
		if err == nil {
			r.Handled = true
			return r, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return r, err
		}
	}
	if stale && s.bug != "ignore revision" {
		r.Stale = s.bug != "refuse instead"
		if s.bug == "leak effect" {
			if _, err := tx.Exec("INSERT INTO log VALUES('charge')"); err != nil {
				return r, err
			}
			return r, tx.Commit()
		}
		return r, nil
	}

	var next, action string
	switch {
	case state == "Open" && event == "Pay":
		next, action = "Paid", "charge"
	case state == "Open" && event == "Cancel":
		next, action = "Cancelled", "cancel"
	case state == "Paid" && event == "Cancel":
		next, action = "Refunded", "refund"
	default:
		r.Reply = "unavailable"
		return r, nil
	}
	if _, err := tx.Exec("UPDATE orders SET state=?, version=version+1", next); err != nil {
		return r, err
	}
	if _, err := tx.Exec("INSERT INTO receipts VALUES(?,?,?)", id, event, next); err != nil {
		return r, err
	}
	if _, err := tx.Exec("INSERT INTO log VALUES(?)", action); err != nil {
		return r, err
	}
	r.Handled, r.Reply = true, next
	return r, tx.Commit()
}

func checkOrders(t *testing.T, policy, actual fsmtest.RevisionPolicy, bug string) error {
	t.Helper()
	cancelled := fsmtest.Observation{State: "Cancelled", Actions: []string{"cancel"}}
	pair := [2]fsmtest.RevisionCommand{
		{ID: "pay-1", Event: "Pay", Reply: "Paid",
			After: fsmtest.Observation{State: "Paid", Actions: []string{"charge"}},
			Retry: fsmtest.RevisionRetry{Reply: "unavailable", After: cancelled}},
		{ID: "cancel-1", Event: "Cancel", Reply: "Cancelled", After: cancelled,
			Retry: fsmtest.RevisionRetry{Handled: true, Committed: true, Reply: "Refunded",
				After: fsmtest.Observation{State: "Refunded", Actions: []string{"charge", "refund"}}}},
	}
	return fsmtest.CheckRevisions(fsmtest.Observation{State: "Open"}, pair, func() fsmtest.RevisionAdapter[string] {
		path := filepath.Join(t.TempDir(), "orders.db")
		db, err := openDB(path)
		if err != nil {
			t.Fatal(err)
		}
		s := &orders{db: db, policy: actual, bug: bug}
		t.Cleanup(func() { s.db.Close() })
		if _, err := db.Exec(`CREATE TABLE orders(state TEXT, version INTEGER);
            INSERT INTO orders VALUES ('Open',7);
            CREATE TABLE receipts(id TEXT PRIMARY KEY,event TEXT,reply TEXT);
            CREATE TABLE log(action TEXT);`); err != nil {
			t.Fatal(err)
		}
		return fsmtest.RevisionAdapter[string]{Policy: policy, Observe: s.observe, Send: s.send,
			Restart: func() error {
				if err := s.db.Close(); err != nil {
					return err
				}
				reopened, err := openDB(path)
				if err == nil {
					s.db = reopened
				}
				return err
			},
		}
	})
}

func TestRevisions(t *testing.T) {
	for _, p := range []fsmtest.RevisionPolicy{fsmtest.ReceiptFirst, fsmtest.RevisionFirst} {
		if err := checkOrders(t, p, p, ""); err != nil {
			t.Fatalf("policy %d: %v", p, err)
		}
		if err := checkOrders(t, p, 1-p, ""); err == nil || !strings.Contains(err.Error(), "old revision retry") {
			t.Fatalf("wrong policy %d: %v", p, err)
		}
	}
	for bug, want := range map[string]string{
		"ignore revision": "one stale revision",
		"refuse instead":  "one stale revision",
		"leak effect":     "after \"pay-1\" won",
	} {
		t.Run(bug, func(t *testing.T) {
			if err := checkOrders(t, 0, 0, bug); err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got %v, want %q", err, want)
			}
		})
	}
}

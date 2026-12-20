package recovery_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest"
)

type service struct {
	db, provider *sql.DB
	bug          string
}

func openService(dir, bug string) (*service, error) {
	db, err := openDB(filepath.Join(dir, "local.db"))
	if err != nil {
		return nil, err
	}
	provider, err := openDB(filepath.Join(dir, "provider.db"))
	if err != nil {
		db.Close()
		return nil, err
	}
	return &service{db, provider, bug}, nil
}

func (s *service) close() error {
	return errors.Join(s.db.Close(), s.provider.Close())
}

func (s *service) setupCancel() error {
	if _, err := s.db.Exec(`CREATE TABLE booking(state TEXT, revision INTEGER, pending INTEGER, owner TEXT);
        INSERT INTO booking VALUES ('Active',7,0,'');
        CREATE TABLE actions(id TEXT, kind TEXT);`); err != nil {
		return err
	}
	_, err := s.provider.Exec("CREATE TABLE attempts(id TEXT, kind TEXT)")
	return err
}

// The local transaction saves one cancellation and its notification intent.
// A retry with a fresh revision may repeat delivery of that intent.
func (s *service) cancel(c call, expected int) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	var owner string
	var pending bool
	if err := tx.QueryRow("SELECT revision, owner, pending FROM booking").Scan(&version, &owner, &pending); err != nil {
		return err
	}
	if expected != version {
		return c.respond("stale")
	}
	if owner != "" && owner != c.id {
		return c.respond("refused")
	}
	if owner == "" || s.bug == "cancel twice" {
		if _, err := tx.Exec("UPDATE booking SET state='Cancelled', revision=revision+1, pending=1, owner=?", c.id); err != nil {
			return err
		}
		if s.bug != "drop action" {
			if _, err := tx.Exec("INSERT INTO actions VALUES(?,'cancel')", c.id); err != nil {
				return err
			}
		}
		pending = true
		if err := c.checkpoint(c.id, fsmtest.BeforeCommit); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if err := c.checkpoint(c.id, fsmtest.AfterCommit); err != nil {
		return err
	}
	if pending {
		if err := s.notify(c); err != nil {
			return err
		}
	}
	return c.respond("cancelled")
}

func (s *service) notify(c call) error {
	if _, err := s.provider.Exec("INSERT INTO attempts VALUES(?,'notify')", c.id); err != nil {
		return err
	}
	if s.bug == "early acknowledgement" {
		if _, err := s.db.Exec("UPDATE booking SET pending=0"); err != nil {
			return err
		}
	}
	if err := c.checkpoint(c.id, fsmtest.AfterDelivery); err != nil {
		return err
	}
	_, err := s.db.Exec("UPDATE booking SET pending=0")
	return err
}

func (s *service) observeCancellation() (fsmtest.RecoveryObservation, error) {
	var got fsmtest.RecoveryObservation
	var pending, version, owner string
	var actions, attempts []byte
	err := s.db.QueryRow(`SELECT state,revision,pending,owner,
        (SELECT json_group_array(id||'/'||kind ORDER BY rowid) FROM actions)
        FROM booking`).Scan(&got.State, &version, &pending, &owner, &actions)
	if err != nil {
		return got, err
	}
	got.Details = map[string]string{"revision": version, "pending": pending, "owner": owner}
	if err := json.Unmarshal(actions, &got.Actions); err != nil {
		return got, err
	}
	if err := s.provider.QueryRow("SELECT json_group_array(id||'/'||kind ORDER BY rowid) FROM attempts").Scan(&attempts); err != nil {
		return got, err
	}
	err = json.Unmarshal(attempts, &got.Attempts)
	return got, err
}

func (s *service) retryCancel(c call) error {
	var revision int
	if err := s.db.QueryRow("SELECT revision FROM booking").Scan(&revision); err != nil {
		return err
	}
	if revision != 7 {
		old := c
		var result string
		old.respond = func(reply string) error { result = reply; return nil }
		if err := s.cancel(old, 7); err != nil {
			return err
		}
		if result != "stale" {
			return fmt.Errorf("old revision returned %q", result)
		}
	}
	return s.cancel(c, revision)
}

func recoveryAdapter(t *testing.T, bug string, setup func(*service) error, observe func(*service) (fsmtest.RecoveryObservation, error), retry func(*service, call) error) fsmtest.RecoveryAdapter {
	t.Helper()
	dir := t.TempDir()
	s, err := openService(dir, bug)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if s != nil {
			s.close()
		}
	})
	if err := setup(s); err != nil {
		t.Fatal(err)
	}
	return fsmtest.RecoveryAdapter{
		Observe: func() (fsmtest.RecoveryObservation, error) { return observe(s) },
		Interrupt: func(id, event string, point fsmtest.RecoveryPoint) (fsmtest.Interruption, error) {
			if err := s.close(); err != nil {
				return fsmtest.Interruption{}, err
			}
			s = nil
			return interrupt(t.Context(), workerRequest{dir, bug, id, event, point})
		},
		Restart: func() error {
			if s != nil {
				if err := s.close(); err != nil {
					return err
				}
			}
			s, err = openService(dir, bug)
			return err
		},
		Retry: func(id, event string) (fsmtest.ClientOutcome, error) {
			var client fsmtest.ClientOutcome
			c := call{id: id, checkpoint: func(string, fsmtest.RecoveryPoint) error { return nil },
				respond: func(reply string) error {
					if client.Reply != "" {
						return errors.New("duplicate reply")
					}
					client.Reply = reply
					return nil
				},
			}
			err := retry(s, c)
			return client, err
		},
	}
}

func cancelled(pending int, attempts ...string) fsmtest.RecoveryObservation {
	return fsmtest.RecoveryObservation{
		Observation: fsmtest.Observation{State: "Cancelled", Actions: []string{"A/cancel"}},
		Details:     map[string]string{"revision": "8", "pending": strconv.Itoa(pending), "owner": "A"},
		Attempts:    attempts,
	}
}

func checkCancellation(t *testing.T, point fsmtest.RecoveryPoint, bug string) error {
	t.Helper()
	active := fsmtest.RecoveryObservation{
		Observation: fsmtest.Observation{State: "Active"},
		Details:     map[string]string{"revision": "7", "pending": "0", "owner": ""},
	}
	c := fsmtest.RecoveryCase{
		ID: "A", Event: "Cancel", Point: point, Initial: active,
		Interrupted: fsmtest.ClientOutcome{Failure: "no reply"},
		Reopened:    cancelled(1),
		Retried:     fsmtest.ClientOutcome{Reply: "cancelled"},
		Final:       cancelled(0, "A/notify"),
	}
	switch point {
	case fsmtest.BeforeCommit:
		c.Reopened = active
	case fsmtest.AfterDelivery:
		c.Reopened = cancelled(1, "A/notify")
		c.Final = cancelled(0, "A/notify", "A/notify")
	}
	return fsmtest.CheckRecovery(c, recoveryAdapter(t, bug, (*service).setupCancel, (*service).observeCancellation, (*service).retryCancel))
}

func TestCancellation(t *testing.T) {
	for _, point := range []fsmtest.RecoveryPoint{fsmtest.BeforeCommit, fsmtest.AfterCommit, fsmtest.AfterDelivery} {
		t.Run(string(point), func(t *testing.T) {
			if err := checkCancellation(t, point, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, tc := range []struct {
		point     fsmtest.RecoveryPoint
		bug, want string
	}{
		{fsmtest.AfterCommit, "drop action", "after restart: local actions"},
		{fsmtest.AfterCommit, "cancel twice", "after retry: details"},
		{fsmtest.AfterDelivery, "early acknowledgement", "after restart: details"},
	} {
		t.Run(tc.bug, func(t *testing.T) {
			if err := checkCancellation(t, tc.point, tc.bug); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

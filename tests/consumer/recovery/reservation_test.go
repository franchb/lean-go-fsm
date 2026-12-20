package recovery_test

import (
	"cmp"
	"reflect"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest"
)

func (s *service) setupInventory() error {
	_, err := s.db.Exec(`CREATE TABLE inventory(available INTEGER CHECK(available >= 0));
        INSERT INTO inventory VALUES (2);
        CREATE TABLE holds(id TEXT PRIMARY KEY);
        CREATE TABLE receipts(id TEXT PRIMARY KEY);`)
	return err
}

// The operation ID protects the inventory debit independently of the receipt.
func (s *service) hold(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	added, err := tx.Exec("INSERT INTO holds VALUES(?) ON CONFLICT DO NOTHING", id)
	if err != nil {
		return err
	}
	count, err := added.RowsAffected()
	if err != nil {
		return err
	}
	if count == 1 || s.bug == "double debit" {
		if _, err := tx.Exec("UPDATE inventory SET available=available-1"); err != nil {
			return err
		}
	}
	if s.bug == "lose hold" {
		return tx.Rollback()
	}
	return tx.Commit()
}

func (s *service) reserve(c call) error {
	if err := s.hold(c.id); err != nil {
		return err
	}
	if s.bug == "early success" {
		if err := c.respond("reserved"); err != nil {
			return err
		}
	}
	if s.bug != "skip checkpoint" {
		if err := c.checkpoint(c.id, fsmtest.NamedPoint("inventory-held")); err != nil {
			return err
		}
	}
	// A second, independently committed statement records the receipt.
	if _, err := s.db.Exec("INSERT INTO receipts VALUES(?) ON CONFLICT DO NOTHING", c.id); err != nil {
		return err
	}
	if s.bug == "early success" {
		return nil
	}
	return c.respond("reserved")
}

func (s *service) observeInventory() (fsmtest.RecoveryObservation, error) {
	var available, held, receipts string
	err := s.db.QueryRow(`SELECT available,
        (SELECT json_group_array(id ORDER BY id) FROM holds),
        (SELECT json_group_array(id ORDER BY id) FROM receipts)
        FROM inventory`).Scan(&available, &held, &receipts)
	if err != nil {
		return fsmtest.RecoveryObservation{}, err
	}
	state := "Open"
	if held != "[]" {
		state = "Held"
	}
	if receipts != "[]" {
		state = "Reserved"
	}
	return fsmtest.RecoveryObservation{
		Observation: fsmtest.Observation{State: state},
		Details:     map[string]string{"available": available, "holds": held, "receipts": receipts},
	}, nil
}

func TestNamedRecovery(t *testing.T) {
	c := fsmtest.RecoveryCase{
		ID: "A", Event: "Reserve", Point: fsmtest.NamedPoint("inventory-held"),
		Initial: fsmtest.RecoveryObservation{
			Observation: fsmtest.Observation{State: "Open"},
			Details:     map[string]string{"available": "2", "holds": "[]", "receipts": "[]"},
		},
		Interrupted: fsmtest.ClientOutcome{Failure: "no reply"},
		Reopened: fsmtest.RecoveryObservation{
			Observation: fsmtest.Observation{State: "Held"},
			Details:     map[string]string{"available": "1", "holds": `["A"]`, "receipts": "[]"},
		},
		Retried: fsmtest.ClientOutcome{Reply: "reserved"},
		Final: fsmtest.RecoveryObservation{
			Observation: fsmtest.Observation{State: "Reserved"},
			Details:     map[string]string{"available": "1", "holds": `["A"]`, "receipts": `["A"]`},
		},
	}
	for _, tc := range []struct{ bug, want string }{
		{"", ""},
		{"lose hold", "after restart: state"},
		{"double debit", "after retry: details"},
		{"early success", "interrupted client"},
		{"skip checkpoint", "boundary was not reached"},
	} {
		t.Run(cmp.Or(tc.bug, "one receipt"), func(t *testing.T) {
			a := recoveryAdapter(t, tc.bug, (*service).setupInventory, (*service).observeInventory, (*service).reserve)
			err := fsmtest.CheckRecovery(c, a)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if tc.bug == "" {
				checkSecondRetry(t, a, c)
			}
		})
	}
}

func checkSecondRetry(t *testing.T, a fsmtest.RecoveryAdapter, c fsmtest.RecoveryCase) {
	t.Helper()
	check := func(stage string) {
		t.Helper()
		got, err := a.Observe()
		if err != nil || !reflect.DeepEqual(got, c.Final) {
			t.Fatalf("%s: got %+v, %v, want %+v", stage, got, err, c.Final)
		}
	}
	if err := a.Restart(); err != nil {
		t.Fatal(err)
	}
	check("reopened with receipt")
	reply, err := a.Retry(c.ID, c.Event)
	if err != nil || reply != c.Retried {
		t.Fatalf("second retry: got %+v, %v, want %+v", reply, err, c.Retried)
	}
	check("second retry")
	if err := a.Restart(); err != nil {
		t.Fatal(err)
	}
	check("reopened after second retry")
}

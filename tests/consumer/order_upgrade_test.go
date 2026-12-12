package consumer_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	d "github.com/franchb/lean-go-fsm/sqlitedeadline"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

func TestInFlightOrderUpgrade(t *testing.T) {
	ctx := t.Context()
	run := func(upgrade bool) []sqliteoutbox.Admission {
		path := filepath.Join(t.TempDir(), "shop.db")
		s := openOrderFile(t, path)
		if err := s.Create(ctx, "o", 123); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyOnce(ctx, "o", "pay", 0, order.EventPay()); err != nil {
			t.Fatal(err)
		}
		for i, e := range []order.Event{order.EventShip(), order.EventDeliver()} {
			if _, err := s.Admit(ctx, "o", fmt.Sprint(i), e); err != nil {
				t.Fatal(err)
			}
		}
		var tokens []d.Token
		if err := s.Outbox.Transaction(ctx, func(tx *sql.Tx) error {
			if err := d.Install(ctx, tx); err != nil {
				return err
			}
			for _, node := range []string{"workflow", "shipping"} {
				owner, err := d.Enter(ctx, tx, "o", node)
				if err != nil {
					return err
				}
				tok, err := d.Arm(ctx, tx, owner, "timeout", 10)
				if err != nil {
					return err
				}
				tokens = append(tokens, tok)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		schema := 1
		if upgrade {
			schema = 2
			for range 2 {
				if err := s.Upgrade(ctx, "o"); err != nil {
					t.Fatal(err)
				}
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = openOrderFile(t, path)
		}
		snap, err := s.Load(ctx, "o")
		if err != nil || snap.Schema != schema || snap.State != order.StatePaid() || snap.Amount.Cents != 123 || snap.Version != 1 {
			t.Fatal(snap, err)
		}
		pay, ok, err := s.LookupCommand(ctx, "o", "pay")
		if err != nil || !ok || pay.Outcome != sqliteoutbox.OutcomeAccepted {
			t.Fatal(pay, err)
		}
		checkIntentCount(t, s.Outbox.DB(), "o", 1, 1)
		if err := s.Outbox.Transaction(ctx, func(tx *sql.Tx) error {
			for i, ix := range []int{1, 0, 0, 1} {
				ok, err := d.Consume(ctx, tx, tokens[ix], 11)
				if err != nil || ok != (i%2 == 1) {
					return fmt.Errorf("callback %d got %v, %v", i, ok, err)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		trace := []sqliteoutbox.Admission{pay}
		for n := range 2 {
			r, ok, err := s.ConsumeNext(ctx, "o")
			if err != nil || !ok || r.CommandID != fmt.Sprint(n) || r.Outcome != sqliteoutbox.OutcomeAccepted {
				t.Fatal(r, err)
			}
			trace = append(trace, r)
		}
		if snap, err := s.Load(ctx, "o"); err != nil || snap.Schema != schema || snap.State != order.StateDelivered() || snap.Version != 3 {
			t.Fatal(snap, err)
		}
		checkIntentCount(t, s.Outbox.DB(), "o", 2, 1)
		checkIntentCount(t, s.Outbox.DB(), "o", 3, 2)
		return trace
	}
	if a, b := run(false), run(true); !reflect.DeepEqual(a, b) {
		t.Fatal(a, b)
	}
}

func TestInvalidPendingUpgrade(t *testing.T) {
	ctx := t.Context()
	s := openOrderFile(t, filepath.Join(t.TempDir(), "orders.db"))
	if err := s.Create(ctx, "o", 99); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Outbox.Admit(ctx, "o", "bad", "unrecognized"); err != nil {
		t.Fatal(err)
	}
	if err := s.Upgrade(ctx, "o"); err == nil {
		t.Fatal("upgraded unknown command")
	}
	if snap, err := s.Load(ctx, "o"); err != nil || snap.Schema != 1 {
		t.Fatal(snap, err)
	}
}

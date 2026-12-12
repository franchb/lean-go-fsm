package consumer_test

import (
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	q "github.com/franchb/lean-go-fsm/sqliteoutbox"
	msg "github.com/franchb/lean-go-fsm/workflowmsg"
)

type parcel struct {
	Order string
	Units int
}

func TestIncompatiblePorts(t *testing.T) {
	out := msg.Port[parcel]{Schema: "parcel/v1", After: map[string]string{"pack": "", "ship": "pack"}}
	for _, in := range []msg.Port[parcel]{
		{Schema: "parcel/v2", After: out.After},
		{Schema: "parcel/v1", After: map[string]string{"pack": ""}},
		{Schema: "parcel/v1", After: map[string]string{"pack": "", "ship": ""}},
	} {
		if link, err := msg.Connect(out, in); link != nil || !errors.Is(err, msg.ErrPort) {
			t.Fatal("generated incompatible port", err)
		}
	}
	cycle := msg.Port[parcel]{Schema: "parcel/v1", After: map[string]string{"ship": "pack", "pack": "ship"}}
	if _, err := msg.Connect(cycle, cycle); !errors.Is(err, msg.ErrPort) {
		t.Fatal(err)
	}
}

func fulfill(state, kind string, p parcel) (string, error) {
	if p.Order != "order/1" || p.Units != 2 {
		return "", errors.New("wrong parcel")
	}
	switch state + "/" + kind {
	case "new/pack":
		return "packed", nil
	case "packed/ship":
		return "sent", nil
	default:
		return "", fmt.Errorf("unexpected %s after %s", kind, state)
	}
}

func TestLinkedWorkflows(t *testing.T) {
	ctx := t.Context()
	out := msg.Port[parcel]{Schema: "parcel/v1", After: map[string]string{"pack": "", "ship": "pack"}}
	in := msg.Port[parcel]{Schema: "parcel/v1", After: map[string]string{"pack": "", "ship": "pack", "cancel": ""}}
	link, err := msg.Connect(out, in)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "linked.db")
	open := func() *q.Queue[string] {
		s, err := q.Open(path, "runs", func(k string, _ []byte) (string, error) { return k, nil }, q.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := open()
	write := func(f func(*sql.Tx) error) {
		t.Helper()
		if err := s.Transaction(ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	const run = "fulfillment/1"
	p := parcel{"order/1", 2}
	first := msg.ID{InstanceID: p.Order, Version: 1}
	second := msg.ID{InstanceID: p.Order, Version: 2}
	events := []order.Event{order.EventPay(), order.EventShip()}
	kinds := map[order.Action]string{order.ActionCharge(): "pack", order.ActionDispatch(): "ship"}
	write(func(tx *sql.Tx) error {
		if _, err := tx.Exec("CREATE TABLE runs(id TEXT PRIMARY KEY,state TEXT);INSERT INTO runs VALUES(?, 'new'),(?, 'new')", run, p.Order); err != nil {
			return err
		}
		if err := msg.Install(ctx, tx); err != nil {
			return err
		}
		if err := msg.Register(ctx, tx, run); err != nil {
			return err
		}
		state := order.Initial()
		for i, id := range []msg.ID{first, second} {
			next, actions := order.Step(state, events[i])
			if len(actions) != 1 {
				return errors.New("unexpected order action count")
			}
			if _, err := tx.Exec("UPDATE runs SET state=? WHERE id=?", next.String(), p.Order); err != nil {
				return err
			}
			state = next
			e, err := link.Effect(kinds[actions[0]], p)
			if err != nil {
				return err
			}
			if err := s.Enqueue(ctx, tx, id.InstanceID, id.Version, []q.Effect{e}); err != nil {
				return err
			}
			var parent *msg.ID
			if i == 1 {
				if err := link.Route(ctx, tx, id, run, nil); !errors.Is(err, msg.ErrPort) {
					t.Fatal(err)
				}
				parent = &first
			}
			if err := link.Route(ctx, tx, id, run, parent); err != nil {
				return err
			}
		}
		return msg.Admit(ctx, tx, second)
	})
	var applied []string
	consume := func(want bool) {
		write(func(tx *sql.Tx) error {
			ok, err := link.Consume(ctx, tx, run, func(tx *sql.Tx, id msg.ID, kind string, value parcel) error {
				var old string
				if err := tx.QueryRow("SELECT state FROM runs WHERE id=?", run).Scan(&old); err != nil {
					return err
				}
				next, err := fulfill(old, kind, value)
				if err != nil {
					return err
				}
				applied = append(applied, next)
				_, err = tx.Exec("UPDATE runs SET state=? WHERE id=?", next, run)
				return err
			})
			if ok != want {
				t.Fatalf("consume %v, want %v: %v", ok, want, err)
			}
			return err
		})
	}
	consume(false)
	admit := func(tx *sql.Tx) error { return msg.Admit(ctx, tx, first) }
	write(admit)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open()
	write(admit)
	consume(true)
	consume(true)
	write(admit)
	consume(false)
	var sent []string
	rows, err := s.DB().Query("SELECT kind FROM outbox ORDER BY version")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		if err := rows.Scan(&kind); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, kind)
	}
	var want []string
	standalone := order.Initial()
	for _, event := range events {
		next, actions := order.Step(standalone, event)
		for _, action := range actions {
			want = append(want, kinds[action])
		}
		standalone = next
	}
	var observed string
	if err := s.DB().QueryRow("SELECT state FROM runs WHERE id=?", p.Order).Scan(&observed); err != nil || observed != standalone.String() {
		t.Fatal(observed, err)
	}
	if rows.Err() != nil || !slices.Equal(sent, want) {
		t.Fatal(sent, rows.Err())
	}
	state := "new"
	for i, kind := range want {
		state, err = fulfill(state, kind, p)
		if err != nil || len(applied) != 2 || applied[i] != state {
			t.Fatal(applied, err)
		}
	}
}

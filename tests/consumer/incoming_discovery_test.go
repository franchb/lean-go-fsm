package consumer_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/order/durable"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// The restarted process receives only the database path. Each worker uses an
// independent connection and competes for the next incoming command.
func TestIncomingDiscoveryWorker(t *testing.T) {
	path := os.Getenv("FSM_DISCOVERY_DB")
	if path == "" {
		t.Skip("subprocess")
	}
	start := make(chan struct{})
	var workers sync.WaitGroup
	for range 2 {
		store, err := durable.Open(path, sqliteoutbox.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { store.Close() })
		workers.Go(func() {
			<-start
			for {
				result, ok, err := store.ConsumeAny(t.Context())
				if err != nil {
					t.Error(err)
					return
				}
				if !ok {
					return
				}
				if !result.Committed || result.InstanceID == "" {
					t.Errorf("invalid committed head: %+v", result)
					return
				}
			}
		})
	}
	close(start)
	workers.Wait()
}

func TestIncomingDiscovery(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "orders.db")
	open := func() *durable.Store {
		s, err := durable.Open(path, sqliteoutbox.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	store := open()
	type workflow struct {
		id     string
		events []order.Event
		final  order.State
	}
	orders := []workflow{
		{"a", []order.Event{order.EventPay(), order.EventShip(), order.EventDeliver()}, order.StateDelivered()},
		{"b", []order.Event{order.EventPay(), order.EventRefund(), order.EventCancel()}, order.StateCancelled()},
	}
	for _, w := range orders {
		if err := store.Create(ctx, w.id, 600); err != nil {
			t.Fatal(err)
		}
		for i, event := range w.events {
			a, err := store.Admit(ctx, w.id, fmt.Sprint(i+1), event)
			if err != nil || a.Sequence != int64(i+1) {
				t.Fatal(a, err)
			}
		}
	}
	if _, err := store.Outbox.DB().Exec("CREATE TRIGGER interrupt_discovery BEFORE INSERT ON command_receipts BEGIN SELECT RAISE(ABORT,'interrupted'); END"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store = open()
	if _, ok, err := store.ConsumeAny(ctx); err == nil || ok {
		t.Fatalf("interrupted consumption: %v, %v", ok, err)
	}
	var pending, receipts, intents int
	counts := "SELECT (SELECT count(*) FROM command_admissions WHERE pending=1), (SELECT count(*) FROM command_receipts), (SELECT count(*) FROM outbox)"
	if err := store.Outbox.DB().QueryRow(counts).Scan(&pending, &receipts, &intents); err != nil || pending != 6 || receipts != 0 || intents != 0 {
		t.Fatal("after rolled-back head", pending, receipts, intents, err)
	}
	for _, w := range orders {
		s, err := store.Load(ctx, w.id)
		if err != nil || s.Version != 0 || s.State != order.Initial() {
			t.Fatal("snapshot advanced on failure", s, err)
		}
	}
	if _, err := store.Outbox.DB().Exec("DROP TRIGGER interrupt_discovery"); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestIncomingDiscoveryWorker$")
	child.Env = append(os.Environ(), "FSM_DISCOVERY_DB="+path)
	if output, err := child.CombinedOutput(); err != nil {
		t.Fatalf("restarted workers: %v\n%s", err, output)
	}

	store = open()
	for _, w := range orders {
		s, err := store.Load(ctx, w.id)
		if err != nil || s.Version != 3 || s.State != w.final {
			t.Fatal(w.id, s, err)
		}
		for i, event := range w.events {
			version := int64(i + 1)
			a, ok, err := store.LookupCommand(ctx, w.id, fmt.Sprint(version))
			if err != nil || !ok || a.Input != event.String() || a.Sequence != version || a.Version != version || a.Outcome != sqliteoutbox.OutcomeAccepted {
				t.Fatal(w.id, version, a, ok, err)
			}
		}
	}
	if err := store.Outbox.DB().QueryRow(counts).Scan(&pending, &receipts, &intents); err != nil || pending != 0 || receipts != 6 || intents != 7 {
		t.Fatal("after restart", pending, receipts, intents, err)
	}
	rows, err := store.Outbox.DB().Query("SELECT upload_id,version,action_index,kind FROM outbox ORDER BY upload_id,version,action_index")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id, kind string
		var version, index int
		if err := rows.Scan(&id, &version, &index, &kind); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s/%d/%d/%s", id, version, index, kind))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{"a/1/0/Order.Action.Charge", "a/2/0/Order.Action.Dispatch", "a/3/0/Order.Action.Confirm", "a/3/1/Order.Action.CloseOrder", "b/1/0/Order.Action.Charge", "b/2/0/Order.Action.Refund", "b/3/0/Order.Action.CloseOrder"}
	if !slices.Equal(got, want) {
		t.Fatalf("persisted intents %v, want %v", got, want)
	}
	if _, ok, err := store.ConsumeAny(ctx); ok || err != nil {
		t.Fatal("empty incoming backlog", ok, err)
	}
}

package consumer_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/runner"
)

func orderFinal(s order.State) bool {
	return s == order.StateDelivered() || s == order.StateCancelled()
}

type orderReceipt = runner.Receipt[order.State, order.Action]

// blockingOrderStore persists each successful save and blocks the first one
// until released. It fails the first save when failFirst is set.
type blockingOrderStore struct {
	path             string
	entered, release chan struct{}
	failFirst        bool
	attempts         []order.Event
	committed        []order.Action
	failure          error
}

func (s *blockingOrderStore) save(_ order.State, e order.Event, next order.State, actions []order.Action) error {
	s.attempts = append(s.attempts, e)
	if len(s.attempts) == 1 {
		close(s.entered)
		<-s.release
		if s.failFirst {
			return s.failure
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.path, data, 0600); err != nil {
		return err
	}
	s.committed = append(s.committed, actions...)
	return nil
}

func checkReceipt(t *testing.T, r *orderReceipt, seq uint64, state order.State, actions []order.Action, wantErr error, terminal bool) {
	t.Helper()
	got, emitted, err := r.Wait()
	if r.Sequence() != seq || got != state || !slices.Equal(emitted, actions) || !errors.Is(err, wantErr) || r.Terminal() != terminal {
		t.Fatalf("receipt %d = %d %v %v %v terminal=%t; want %d %v %v %v terminal=%t",
			seq, r.Sequence(), got, emitted, err, r.Terminal(), seq, state, actions, wantErr, terminal)
	}
}

const terminalRestart = "LEAN_GO_FSM_TEST_TERMINAL_RESTART"

func TestOrderMailboxClosesAfterCancelSave(t *testing.T) {
	if path := os.Getenv(terminalRestart); path != "" {
		restoreClosedOrder(t, path)
		return
	}
	path := filepath.Join(t.TempDir(), "order.json")
	synctest.Test(t, func(t *testing.T) {
		store := &blockingOrderStore{path: path, entered: make(chan struct{}), release: make(chan struct{})}
		box := runner.NewTerminalMailbox(order.StateCreated(), order.Step, store.save, orderFinal)
		finish := box.Submit(order.EventCancel())
		<-store.entered
		queued := []*orderReceipt{box.Submit(order.EventPay()), box.Submit(order.EventShip()), box.Submit(order.EventCancel())}
		if box.Closed() || box.State() != order.StateCreated() {
			t.Fatalf("closed or published %v before the Cancel save returned", box.State())
		}
		close(store.release)

		checkReceipt(t, finish, 1, order.StateCancelled(), []order.Action{order.ActionCloseOrder()}, nil, true)
		for i, r := range queued {
			checkReceipt(t, r, uint64(i+2), order.StateCancelled(), nil, runner.ErrClosed, true)
		}
		late := box.Submit(order.EventRefund())
		checkReceipt(t, late, 5, order.StateCancelled(), nil, runner.ErrClosed, true)
		if !box.Closed() || !slices.Equal(store.attempts, []order.Event{order.EventCancel()}) ||
			!slices.Equal(store.committed, []order.Action{order.ActionCloseOrder()}) {
			t.Fatalf("saves %v committed %v closed=%t; want one Cancel save with one CloseOrder", store.attempts, store.committed, box.Closed())
		}
	})
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestOrderMailboxClosesAfterCancelSave$")
	child.Env = append(os.Environ(), terminalRestart+"="+path)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("restarted order service: %v\n%s", err, out)
	}
}

// restoreClosedOrder runs in a fresh process. The restored final state closes
// the mailbox before any command reaches step or save.
func restoreClosedOrder(t *testing.T, path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var restored order.State
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	box := runner.NewTerminalMailbox(restored, func(order.State, order.Event) (order.State, []order.Action) {
		t.Fatal("restored closed mailbox dispatched a command")
		return order.State{}, nil
	}, func(order.State, order.Event, order.State, []order.Action) error {
		t.Fatal("restored closed mailbox saved a command")
		return nil
	}, orderFinal)
	if !box.Closed() {
		t.Fatalf("restored %v is open", restored)
	}
	for i, e := range []order.Event{order.EventPay(), order.EventCancel()} {
		checkReceipt(t, box.Submit(e), uint64(i+1), order.StateCancelled(), nil, runner.ErrClosed, true)
	}
}

func TestOrderMailboxStaysOpenAfterFailedCancelSave(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		offline := errors.New("save failed")
		store := &blockingOrderStore{path: filepath.Join(t.TempDir(), "order.json"),
			entered: make(chan struct{}), release: make(chan struct{}), failFirst: true, failure: offline}
		box := runner.NewTerminalMailbox(order.StateCreated(), order.Step, store.save, orderFinal)
		finish := box.Submit(order.EventCancel())
		<-store.entered
		pay, ship := box.Submit(order.EventPay()), box.Submit(order.EventShip())
		close(store.release)

		checkReceipt(t, finish, 1, order.StateCreated(), nil, offline, false)
		checkReceipt(t, pay, 2, order.StatePaid(), []order.Action{order.ActionCharge()}, nil, false)
		checkReceipt(t, ship, 3, order.StateShipped(), []order.Action{order.ActionDispatch()}, nil, false)
		if box.Closed() {
			t.Fatal("a failed final save closed the mailbox")
		}
		deliver := box.Submit(order.EventDeliver())
		checkReceipt(t, deliver, 4, order.StateDelivered(), []order.Action{order.ActionConfirm(), order.ActionCloseOrder()}, nil, true)
		checkReceipt(t, box.Submit(order.EventCancel()), 5, order.StateDelivered(), nil, runner.ErrClosed, true)
		want := []order.Action{order.ActionCharge(), order.ActionDispatch(), order.ActionConfirm(), order.ActionCloseOrder()}
		if !slices.Equal(store.committed, want) {
			t.Fatalf("committed %v, want %v", store.committed, want)
		}
	})
}

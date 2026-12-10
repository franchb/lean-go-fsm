package runner_test

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/runner"
)

type proposal struct {
	previous, next order.State
	event          order.Event
	actions        []order.Action
}

type submission struct {
	event   order.Event
	receipt *runner.Receipt[order.State, order.Action]
}

func TestMailboxConcurrentAdmission(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var attempts []proposal
		entered, release := make(chan struct{}), make(chan struct{})
		offline := errors.New("save failed")
		initial := order.StateCreated()
		box := runner.NewMailbox(initial, order.Step, func(s order.State, e order.Event, next order.State, actions []order.Action) error {
			attempts = append(attempts, proposal{s, next, e, actions})
			if len(attempts) == 1 {
				close(entered)
				<-release
			}
			if len(attempts) == 2 {
				return offline
			}
			return nil
		})

		pay := order.EventPay()
		first := submission{pay, box.Submit(pay)}
		<-entered
		start := make(chan struct{})
		admissions := make(chan submission, 2)
		for _, event := range []order.Event{order.EventShip(), order.EventRefund()} {
			go func() {
				<-start
				admissions <- submission{event, box.Submit(event)}
			}()
		}
		close(start)
		// Both racing callers can observe admission while the first save is blocked.
		second, third := <-admissions, <-admissions
		if second.receipt.Sequence() > third.receipt.Sequence() {
			second, third = third, second
		}
		if got := box.State(); got != initial {
			t.Errorf("published %v before the save returned, want %v", got, initial)
		}
		close(release)

		// Wait for the last command first. Each earlier caller must still get its own result.
		third.receipt.Wait()
		committed := checkSerialReceipts(t, initial, attempts, []submission{first, second, third}, offline)
		if got := box.State(); got != committed {
			t.Errorf("final state = %v, want %v", got, committed)
		}
	})
}

func checkSerialReceipts(t *testing.T, initial order.State, attempts []proposal, admissions []submission, secondSaveErr error) order.State {
	t.Helper()
	if len(attempts) != len(admissions) {
		t.Fatalf("got %d save attempts for %d admissions", len(attempts), len(admissions))
	}
	committed := initial
	for i, sub := range admissions {
		if got := sub.receipt.Sequence(); got != uint64(i+1) {
			t.Fatalf("admission %d has sequence %d", i+1, got)
		}
		next, actions := order.Step(committed, sub.event)
		p := attempts[i]
		if p.previous != committed || p.event != sub.event || p.next != next || !slices.Equal(p.actions, actions) {
			t.Fatalf("save %d = %+v, want %v on %v -> %v %v", i+1, p, committed, sub.event, next, actions)
		}
		var wantErr error
		if i == 1 {
			wantErr, actions = secondSaveErr, nil
		} else {
			committed = next
		}
		state, emitted, err := sub.receipt.Wait()
		if state != committed || !slices.Equal(emitted, actions) || !errors.Is(err, wantErr) {
			t.Fatalf("receipt %d = %v %v %v, want %v %v %v", i+1, state, emitted, err, committed, actions, wantErr)
		}
	}
	return committed
}

func TestMailboxKeepsReceiptAfterNextDispatch(t *testing.T) {
	buffer := make([]int, 2)
	box := runner.NewMailbox(10, func(s, event int) (int, []int) {
		buffer[0], buffer[1] = s, event
		return s + event, buffer
	}, nil)
	first := box.Submit(2)
	_, actions, _ := first.Wait()
	actions[0] = -1
	second := box.Submit(5)
	state, actions, err := second.Wait()
	if second.Sequence() != 2 || state != 17 || !slices.Equal(actions, []int{12, 5}) || err != nil {
		t.Fatalf("second receipt = %d, %d %v %v", second.Sequence(), state, actions, err)
	}
	state, actions, err = first.Wait()
	if state != 12 || !slices.Equal(actions, []int{10, 2}) || err != nil {
		t.Fatalf("first receipt = %d %v %v", state, actions, err)
	}
}

func TestTerminalMailboxClosesAfterCommittedFinalState(t *testing.T) {
	final := func(s int) bool { return s >= 10 }
	saves := 0
	box := runner.NewTerminalMailbox(0, func(s, event int) (int, []int) { return s + event, []int{event} },
		func(_, _, _ int, _ []int) error {
			saves++
			if saves == 1 {
				return errors.New("offline")
			}
			return nil
		}, final)
	failed, opened, finished := box.Submit(10), box.Submit(4), box.Submit(6)
	if _, _, err := failed.Wait(); err == nil || failed.Terminal() {
		t.Fatal("a failed save into a final state closed the mailbox")
	}
	if s, as, err := opened.Wait(); s != 4 || !slices.Equal(as, []int{4}) || err != nil || opened.Terminal() {
		t.Fatalf("command after failed save = %d %v %v", s, as, err)
	}
	if s, as, err := finished.Wait(); s != 10 || !slices.Equal(as, []int{6}) || err != nil || !finished.Terminal() || !box.Closed() {
		t.Fatalf("final commit = %d %v %v", s, as, err)
	}
	late := box.Submit(1)
	if s, as, err := late.Wait(); s != 10 || len(as) != 0 || !errors.Is(err, runner.ErrClosed) || !late.Terminal() || late.Sequence() != 4 {
		t.Fatalf("late command = %d %v %v", s, as, err)
	}
	if saves != 3 {
		t.Fatalf("got %d saves, want 3", saves)
	}
}

func TestTerminalMailboxRestoredInFinalStateStartsClosed(t *testing.T) {
	box := runner.NewTerminalMailbox(12, func(int, int) (int, []int) {
		t.Fatal("closed mailbox dispatched a command")
		return 0, nil
	}, nil, func(s int) bool { return s >= 10 })
	r := box.Submit(1)
	if s, _, err := r.Wait(); s != 12 || !errors.Is(err, runner.ErrClosed) || !r.Terminal() || !box.Closed() {
		t.Fatalf("restored final mailbox = %d %v", s, err)
	}
	if plain := runner.NewMailbox(12, func(s, e int) (int, []int) { return s + e, nil }, nil).Submit(1); plain.Terminal() {
		t.Fatal("NewMailbox reported a terminal receipt")
	}
}

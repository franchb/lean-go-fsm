package consumer_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/approvalhold"
	connection "github.com/franchb/lean-go-fsm/examples/connection/machine"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
)

type payment struct{ Cents int }
type dial struct{ Endpoint string }

type approvalCheckpoint struct {
	Order      order.State
	Payment    approvalhold.Hold[payment]
	Connection connection.State
	Dial       approvalhold.Hold[dial]
	PayToken   approvalhold.Token
	DialToken  approvalhold.Token
}

func TestApprovalHoldsAcrossWorkflows(t *testing.T) {
	const worker = "LEAN_GO_FSM_RESTORE_APPROVAL_HOLDS"
	if os.Getenv(worker) == "" {
		pay, pt, err := approvalhold.New[payment](41).Prepare(payment{750})
		if err != nil {
			t.Fatal(err)
		}
		connect, ct, err := approvalhold.New[dial](42).Prepare(dial{"primary"})
		if err != nil {
			t.Fatal(err)
		}
		if pt.Attempt != 1 || ct.Attempt != pt.Attempt {
			t.Fatalf("expected equal first attempts: %v, %v", pt, ct)
		}
		if next, _, err := pay.Prepare(payment{100}); !errors.Is(err, approvalhold.ErrBusy) || next != pay {
			t.Fatal("a second payment replaced the pending one")
		}
		b, err := json.Marshal(approvalCheckpoint{order.Initial(), pay, connection.Initial(), connect, pt, ct})
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestApprovalHoldsAcrossWorkflows$")
		cmd.Env = append(os.Environ(), worker+"=1")
		cmd.Stdin = bytes.NewReader(b)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("restored worker: %v\n%s", err, out)
		}
		return
	}

	var c approvalCheckpoint
	if err := json.NewDecoder(os.Stdin).Decode(&c); err != nil {
		t.Fatal(err)
	}
	if c.Order != order.StateCreated() || c.Connection != connection.StateIdle() {
		t.Fatal("a held workflow left its source before approval")
	}
	if next, _, ok := c.Payment.Approve(c.DialToken); ok || next != c.Payment {
		t.Fatal("dial token released payment")
	}
	if next, ok := c.Dial.Cancel(c.PayToken); ok || next != c.Dial {
		t.Fatal("payment token cancelled dial")
	}
	paid, command, ok := c.Payment.Approve(c.PayToken)
	if !ok || command.Cents != 750 {
		t.Fatalf("restored payment = %v, %v", command, ok)
	}
	state, actions := order.Step(c.Order, order.EventPay())
	if state != order.StatePaid() || !slices.Equal(actions, []order.Action{order.ActionCharge()}) {
		t.Fatalf("pay = %v, %v", state, actions)
	}
	if _, _, ok := paid.Approve(c.PayToken); ok {
		t.Fatal("duplicate approval charged a second time")
	}

	cancelled, ok := c.Dial.Cancel(c.DialToken)
	if !ok {
		t.Fatal("matching cancellation rejected")
	}
	held, fresh, err := cancelled.Prepare(dial{"backup"})
	if err != nil || fresh.Attempt != c.DialToken.Attempt+1 {
		t.Fatalf("next dial = %v, %v", fresh, err)
	}
	if next, _, ok := held.Approve(c.DialToken); ok || next != held {
		t.Fatal("cancelled token released the replacement dial")
	}
	_, target, ok := held.Approve(fresh)
	if !ok || target.Endpoint != "backup" {
		t.Fatalf("released dial = %v, %v", target, ok)
	}
	connected, effects := connection.Step(c.Connection, connection.EventConnect())
	if connected != connection.StateConnecting() || !slices.Equal(effects, []connection.Action{connection.ActionDial()}) {
		t.Fatalf("connect = %v, %v", connected, effects)
	}
}

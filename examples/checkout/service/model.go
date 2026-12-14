// Package service is a restartable reference checkout with a single payment,
// a stock reservation and reverse compensation on failed shipping.
package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/saga"
	w "github.com/franchb/lean-go-fsm/workflow"
)

type Snapshot struct {
	Schema  int
	Version int64
	State   order.State
	Phase   string
	Pending string
	saga.Cancellation
}

type command struct{ Kind, Key string }
type Reply struct{ Phase, Reason string }

var commands = w.Contract[command, Reply]{Schema: "checkout/v1", Handle: transition}

func initial() ([]byte, error) {
	return json.Marshal(Snapshot{Schema: 1, State: order.Initial(), Phase: "created"})
}

func restore(b []byte) (Snapshot, error) {
	var s Snapshot
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	if s.Schema != 1 || s.Version < 0 || !s.valid() {
		return s, errors.New("unsupported checkout snapshot")
	}
	return s, nil
}

// Fail closed on truncated confirmation stacks and mismatched action keys.
// Refused commands can advance the version while an earlier action is pending.
func (s Snapshot) valid() bool {
	both := []string{"refund", "release"}
	undo := []string{"release", "refund"}
	var state order.State
	var action string
	var confirmed, undone []string
	if s.Phase != "cancelling" && s.Waiting != nil {
		return false
	}
	switch s.Phase {
	case "created":
		state = order.Initial()
	case "charging":
		state, action = order.StatePaid(), "charge"
	case "reserving":
		state, action, confirmed = order.StatePaid(), "reserve", both[:1]
	case "ready":
		state, confirmed = order.StatePaid(), both
	case "shipping":
		state, action, confirmed = order.StateShipped(), "ship", both
	case "delivered":
		state, confirmed = order.StateDelivered(), both
	case "cancelling":
		if s.Waiting == nil || s.Waiting.Key != s.Pending {
			return false
		}
		state = order.StateRefunding()
		switch s.Waiting.Undo {
		case "refund":
			action = "charge"
		case "release":
			action, confirmed = "reserve", both[:1]
		default:
			return false
		}
	case "refund-only":
		state, confirmed, action = order.StateRefunding(), both[:1], "refund"
	case "rollback":
		if len(s.Undone) >= len(undo) {
			return false
		}
		state, confirmed, undone, action = order.StateRefunding(), both, undo[:len(s.Undone)], undo[len(s.Undone)]
	case "cancelled":
		return s.State == order.StateCancelled() && s.Pending == "" && s.validCompensations()
	default:
		return false
	}
	if state != s.State || !slices.Equal(s.Confirmed, confirmed) || !slices.Equal(s.Undone, undone) {
		return false
	}
	if action == "" {
		return s.Pending == ""
	}
	part := strings.TrimSuffix(strings.TrimPrefix(s.Pending, action+"-"), "-0")
	version, err := strconv.ParseInt(part, 10, 64)
	return err == nil && version > 0 && version <= s.Version && s.Pending == key(action, version, 0)
}

func (s Snapshot) validCompensations() bool {
	if !s.Complete() || len(s.Confirmed) > 2 {
		return false
	}
	expected := []string{"refund", "release"}[:len(s.Confirmed)]
	if !slices.Equal(s.Confirmed, expected) {
		return false
	}
	slices.Reverse(expected)
	return slices.Equal(s.Undone, expected)
}

// The same key survives a worker crash and a new lease token.
func key(kind string, v int64, index int) string { return fmt.Sprintf("%s-%d-%d", kind, v, index) }

func transition(raw []byte, c command) (w.Result[Reply], error) {
	var d w.Result[Reply]
	s, err := restore(raw)
	if err != nil {
		return d, err
	}
	s.Version++
	action, reason := s.apply(c)
	d.Accepted = reason == ""
	d.Reason = reason
	d.Reply = Reply{s.Phase, reason}
	if action != "" {
		s.Pending = key(action, s.Version, 0)
		d.Effects = []w.Effect{{Kind: action, Payload: []byte(s.Pending)}}
	}
	d.Snapshot, err = json.Marshal(s)
	return d, err
}

func (s *Snapshot) apply(c command) (string, string) {
	switch c.Kind {
	case "cancel":
		return s.cancel()
	case "pay":
		if s.Phase != "created" {
			return "", "unavailable"
		}
		s.State, _ = order.Step(s.State, order.EventPay())
		s.Phase = "charging"
		return "charge", ""
	case "ship":
		if s.Phase != "ready" || !slices.Equal(s.Confirmed, []string{"refund", "release"}) {
			return "", "not-ready"
		}
		s.State, _ = order.Step(s.State, order.EventShip())
		s.Phase = "shipping"
		return "ship", ""
	case "ok", "failed":
		if s.Pending == "" || c.Key != s.Pending {
			return "", "stale-result"
		}
		if c.Kind == "failed" && s.Phase != "shipping" && s.Phase != "cancelling" {
			return "", "unexpected-failure"
		}
	default:
		return "", "unknown"
	}
	switch s.Phase {
	case "charging":
		s.Confirmed = append(s.Confirmed, "refund")
		s.Phase = "reserving"
		return "reserve", ""
	case "reserving":
		s.Confirmed = append(s.Confirmed, "release")
		s.Phase = "ready"
		s.Pending = ""
	case "shipping":
		if c.Kind == "failed" {
			s.State, _ = order.Step(s.State, order.EventCancel())
			return s.compensate()
		}
		s.State, _ = order.Step(s.State, order.EventDeliver())
		s.Phase = "delivered"
		s.Pending = ""
	case "cancelling":
		if !s.Settle(c.Key, c.Kind == "ok") {
			return "", "stale-result"
		}
		return s.compensate()
	case "rollback", "refund-only":
		// The exact delivery key was checked above, including its version.
		next, ok := s.Next()
		if !ok || !s.Ack(next) {
			return "", "stale-result"
		}
		return s.compensate()
	default:
		return "", "stale-result"
	}
	return "", ""
}

// Cancellation is a command boundary. Already issued work must be settled
// with its original idempotency key before we know what to compensate.
func (s *Snapshot) cancel() (string, string) {
	switch s.Phase {
	case "created":
		s.State, _ = order.Step(s.State, order.EventCancel())
		s.Phase = "cancelled"
		return "", ""
	case "charging", "reserving":
		undo := "refund"
		if s.Phase == "reserving" {
			undo = "release"
		}
		s.Waiting = &saga.Outstanding{Key: s.Pending, Undo: undo}
		s.State, _ = order.Step(s.State, order.EventCancel())
		s.Phase = "cancelling"
		return "", ""
	case "ready":
		s.State, _ = order.Step(s.State, order.EventCancel())
		return s.compensate()
	case "shipping", "delivered":
		return "", "too-late"
	default:
		return "", "already-cancelling"
	}
}

func (s *Snapshot) compensate() (string, string) {
	if action, ok := s.Next(); ok {
		s.Phase = "rollback"
		if len(s.Confirmed) == 1 {
			s.Phase = "refund-only"
		}
		return action, ""
	}
	s.State, _ = order.Step(s.State, order.EventRefund())
	s.Phase = "cancelled"
	s.Pending = ""
	return "", ""
}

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
	w "github.com/franchb/lean-go-fsm/workflow"
)

type Snapshot struct {
	Schema    int
	Version   int64
	State     order.State
	Phase     string
	Pending   string
	Confirmed []string
	Undone    []string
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
	case "rollback":
		if len(s.Undone) >= len(undo) {
			return false
		}
		state, confirmed, undone, action = order.StateRefunding(), both, undo[:len(s.Undone)], undo[len(s.Undone)]
	case "cancelled":
		state, confirmed, undone = order.StateCancelled(), both, undo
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
		if c.Kind == "failed" && s.Phase != "shipping" {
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
			s.Phase = "rollback"
			return s.Confirmed[len(s.Confirmed)-1], ""
		}
		s.State, _ = order.Step(s.State, order.EventDeliver())
		s.Phase = "delivered"
		s.Pending = ""
	case "rollback":
		i := len(s.Confirmed) - 1 - len(s.Undone)
		if i < 0 {
			return "", "stale-result"
		}
		s.Undone = append(s.Undone, s.Confirmed[i])
		if i > 0 {
			return s.Confirmed[i-1], ""
		}
		s.State, _ = order.Step(s.State, order.EventRefund())
		s.Phase = "cancelled"
		s.Pending = ""
	default:
		return "", "stale-result"
	}
	return "", ""
}

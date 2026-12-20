package reservation_test

import (
	_ "embed"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest"
)

const (
	initial     = "GoReservation.State.New"
	held        = "GoReservation.State.Held"
	declined    = "GoReservation.State.Declined"
	event       = "GoReservation.Event."
	available   = event + "ReserveAvailable"
	unavailable = event + "ReserveUnavailable"
	retry       = event + "Retry"
	confirm     = event + "Confirm"
	audit       = event + "Audit"
)

// This consumer implements its own handler, independent of the interpreter
// and generated package. Capacity can return after a durable refusal.
func reservationHandler(wrongReply bool) fsmtest.OutcomeAdapter {
	obs := fsmtest.Observation{State: initial}
	return fsmtest.OutcomeAdapter{
		Observe: func() (fsmtest.Observation, error) { return obs, nil },
		Send: func(id, input string) (bool, string, error) {
			switch {
			case obs.State == initial && input == available:
				obs.State = held
				obs.Actions = append(obs.Actions, "GoReservation.Action.Hold", "GoReservation.Action.Log")
				return true, "Reserved", nil
			case obs.State == initial && input == unavailable:
				obs.State = declined
				if wrongReply {
					return true, "Reserved", nil
				}
				return true, "SoldOut", nil
			case obs.State == declined && input == retry:
				return true, "SoldOut", nil
			case obs.State == held && input == audit:
				return true, "NoReply", nil
			case obs.State == held && input == confirm:
				return true, "Déjà confirmé", nil
			default:
				return false, "", nil
			}
		},
	}
}

//go:embed outcomes.json
var singleCommands []byte

func loadSuite(t *testing.T, data []byte, commands int) *fsmtest.OutcomeSpec {
	t.Helper()
	spec, err := fsmtest.ParseOutcomes(data, "GoReservation", initial, available, unavailable, retry, confirm, audit)
	if err != nil {
		t.Fatal(err)
	}
	if spec.TestedCommands() != commands {
		t.Fatalf("expected %d tested commands per case, got %d", commands, spec.TestedCommands())
	}
	return spec
}

func TestHandlerOutcomes(t *testing.T) {
	spec := loadSuite(t, singleCommands, 1)
	fsmtest.CheckOutcomes(t, spec, func(*testing.T) fsmtest.OutcomeAdapter { return reservationHandler(false) })
	bad := reservationHandler(true)
	ok, reply, err := bad.Send("1", unavailable)
	obs, readErr := bad.Observe()
	if err != nil || readErr != nil || !ok || obs.State != declined || len(obs.Actions) != 0 || reply != "Reserved" {
		t.Fatal("wrong-reply control", obs, err, readErr)
	}
	err = fsmtest.ReplayOutcomes(spec, func() fsmtest.OutcomeAdapter { return reservationHandler(true) })
	if err == nil || !strings.Contains(err.Error(), `result="Reserved", want "SoldOut"`) {
		t.Fatal(err)
	}
}

//go:embed pairs.json
var commandPairs []byte

func TestReservationPairs(t *testing.T) {
	spec := loadSuite(t, commandPairs, 2)
	fsmtest.CheckOutcomes(t, spec, func(*testing.T) fsmtest.OutcomeAdapter { return reservationHandler(false) })
	err := fsmtest.ReplayOutcomes(spec, func() fsmtest.OutcomeAdapter {
		a := reservationHandler(false)
		send := a.Send
		a.Send = func(id, input string) (bool, string, error) {
			ok, result, err := send(id, input)
			if input == retry && ok {
				result = "Reserved"
			}
			return ok, result, err
		}
		return a
	})
	if err == nil || !strings.Contains(err.Error(), "Retry") || !strings.Contains(err.Error(), "SoldOut") {
		t.Fatal(err)
	}
}

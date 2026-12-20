package fsmtest

import (
	"errors"
	"strings"
	"testing"
)

func TestRecoveryChecks(t *testing.T) {
	active := RecoveryObservation{Observation: Observation{State: "active"}}
	local := RecoveryObservation{Observation: Observation{State: "cancelled", Actions: []string{"cancel"}}}
	notified := local
	notified.Attempts = []string{"notify"}
	c := RecoveryCase{ID: "1", Event: "cancel", Point: AfterCommit,
		Initial: active, Reopened: local, Final: notified,
		Interrupted: ClientOutcome{Failure: "no reply"}, Retried: ClientOutcome{Reply: "ok"}}
	for _, tc := range []struct {
		fault, want string
	}{
		{"", ""},
		{"missing point", "boundary was not reached"},
		{"wrong ID", "boundary was not reached"},
		{"early reply", "interrupted client"},
		{"restart failed", "offline"},
		{"lost write", "after restart: state"},
		{"extra write", "after retry: local actions"},
		{"no delivery", "after retry: delivery attempts"},
		{"wrong reply", "retry client"},
	} {
		t.Run(tc.fault, func(t *testing.T) {
			obs := active
			a := RecoveryAdapter{
				Observe: func() (RecoveryObservation, error) { return obs, nil },
				Interrupt: func(id, event string, point RecoveryPoint) (Interruption, error) {
					stop := Interruption{id, point, ClientOutcome{Failure: "no reply"}}
					switch tc.fault {
					case "missing point":
						stop.Point = ""
					case "wrong ID":
						stop.ID = "2"
					case "early reply":
						stop.Client = ClientOutcome{Reply: "ok"}
					}
					return stop, nil
				},
				Restart: func() error {
					if tc.fault == "restart failed" {
						return errors.New("offline")
					}
					if tc.fault != "lost write" {
						obs = local
					}
					return nil
				},
				Retry: func(id, event string) (ClientOutcome, error) {
					if id != "1" || event != "cancel" {
						t.Fatalf("retry changed command: %q %q", id, event)
					}
					obs = notified
					switch tc.fault {
					case "extra write":
						obs.Actions = []string{"cancel", "cancel"}
					case "no delivery":
						obs.Attempts = nil
					case "wrong reply":
						return ClientOutcome{Failure: "timeout"}, nil
					}
					return ClientOutcome{Reply: "ok"}, nil
				},
			}
			err := CheckRecovery(c, a)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestNamedPointIdentity(t *testing.T) {
	state := RecoveryObservation{Observation: Observation{State: "open"}}
	c := RecoveryCase{
		ID: "a", Event: "reserve", Initial: state, Reopened: state, Final: state,
		Interrupted: ClientOutcome{Failure: "no reply"}, Retried: ClientOutcome{Reply: "ok"},
	}
	a := RecoveryAdapter{
		Observe: func() (RecoveryObservation, error) { return state, nil },
		Interrupt: func(id, event string, p RecoveryPoint) (Interruption, error) {
			return Interruption{ID: id, Point: NamedPoint("other"), Client: c.Interrupted}, nil
		},
		Restart: func() error { t.Fatal("restarted after a missed checkpoint"); return nil },
		Retry: func(id, event string) (ClientOutcome, error) {
			t.Fatal("retried after a missed checkpoint")
			return ClientOutcome{}, nil
		},
	}
	for _, point := range []RecoveryPoint{"", NamedPoint(""), NamedPoint("   "), "typo"} {
		c.Point = point
		if err := CheckRecovery(c, a); err == nil || !strings.Contains(err.Error(), "invalid recovery point") {
			t.Fatalf("point %q: %v", point, err)
		}
	}
	c.Point = NamedPoint("held")
	if err := CheckRecovery(c, a); err == nil || !strings.Contains(err.Error(), "boundary was not reached") {
		t.Fatalf("wrong point: %v", err)
	}
}

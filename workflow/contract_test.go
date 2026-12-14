package workflow

import (
	"errors"
	"math"
	"strings"
	"testing"
)

func TestWireIdentity(t *testing.T) {
	type command struct{ Attempt uint64 }
	api := Contract[command, uint64]{Schema: "ack/v1",
		Validate: func(c command) error {
			if c.Attempt == 0 {
				return errors.New("empty attempt")
			}
			return nil
		},
		Handle: func(_ []byte, c command) (Result[uint64], error) {
			return Result[uint64]{Accepted: true, Reply: c.Attempt}, nil
		},
	}
	input, err := api.Command(command{math.MaxUint64})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{input + " ", strings.ReplaceAll(input, "ack/v1", "ack/v2"), strings.ReplaceAll(input, "18446744073709551615", "0"), strings.ReplaceAll(input, "Attempt", "Ignored")} {
		if _, err := api.Step(nil, bad); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	d, err := api.Step(nil, input)
	if err != nil {
		t.Fatal(err)
	}
	r := Receipt{Input: input, Committed: true, Reply: d.Reply}
	if v, err := api.Response(r); v != math.MaxUint64 || err != nil {
		t.Fatal(v, err)
	}
	for _, reply := range []string{"", d.Reply + " ", strings.ReplaceAll(d.Reply, "ack/v1", "ack/v2")} {
		r.Reply = reply
		if _, err := api.Response(r); err == nil {
			t.Fatal(reply)
		}
	}
}

func TestStepOrBlock(t *testing.T) {
	transient := errors.New("unavailable")
	api := Contract[int, string]{Schema: "test/v1", Handle: func([]byte, int) (Result[string], error) {
		return Result[string]{}, transient
	}}
	input, err := api.Command(1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.StepOrBlock(nil, input); !errors.Is(err, transient) {
		t.Fatal("unexpected handler error", err)
	}
	invalid := errors.New("invalid input")
	api.Validate = func(int) error { return invalid }
	if _, err := api.Step(nil, input); !errors.Is(err, invalid) {
		t.Fatal("lost validation error", err)
	}
	if _, err := api.StepOrBlock(nil, input); !errors.Is(err, Block("invalid-input")) {
		t.Fatal("expected a block request", err)
	}
}

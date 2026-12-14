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

func TestVersionedStepFailures(t *testing.T) {
	old := Contract[int, bool]{Schema: "v1"}
	current := Contract[string, string]{Schema: "v2", Validate: func(c string) error {
		if c == "" {
			return errors.New("empty")
		}
		return nil
	}, Handle: func([]byte, string) (Result[string], error) { return Result[string]{Reply: "yes"}, nil }}
	fail := errors.New("cannot project")
	migration := Migrate(old, func(n int) (string, error) {
		if n < 0 {
			return "", errors.New("unsupported")
		}
		if n == 0 {
			return "", nil
		}
		return "ok", nil
	}, func(string) (bool, error) { return false, fail })
	if _, err := VersionedStep(current, migration, migration); err == nil {
		t.Fatal("duplicate route")
	}
	if _, err := VersionedStep(current, Migration[string, string]{}); err == nil {
		t.Fatal("missing converters")
	}
	worker, err := VersionedStep(current, migration)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		wire string
		want error
	}{
		{`{"schema":"future","value":1}`, Block("unsupported-schema")},
		{`{"schema":"v1","value":-1}`, Block("migration-failed")},
		{`{"schema":"v1","value":0}`, Block("invalid-input")},
		{`{"schema":"v1","value":1} `, Block("invalid-input")},
		{`{"schema":"v1","value":1}`, fail},
	} {
		if _, err := worker(nil, tc.wire); !errors.Is(err, tc.want) {
			t.Fatal(tc.wire, err)
		}
	}
}

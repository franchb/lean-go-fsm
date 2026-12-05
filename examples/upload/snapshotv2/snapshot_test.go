package snapshotv2_test

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/examples/upload/snapshotv2"
)

func TestAttemptWords(t *testing.T) {
	for _, tc := range []struct {
		attempt   uint64
		high, low uint32
	}{
		{0, 0, 0}, {1<<32 - 1, 0, math.MaxUint32}, {1 << 32, 1, 0},
		{1<<53 + 1, 1 << 21, 1}, {math.MaxUint64, math.MaxUint32, math.MaxUint32},
	} {
		s := upload.Session{State: machine.StatePausedAfterAwaitingAck(), Data: machine.Data{Part: 42, Attempt: tc.attempt}}
		b, err := snapshotv2.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		var high, low uint32
		if err := json.Unmarshal(fields["attemptHigh"], &high); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(fields["attemptLow"], &low); err != nil {
			t.Fatal(err)
		}
		if high != tc.high || low != tc.low {
			t.Errorf("attempt %d encoded as %d:%d", tc.attempt, high, low)
		}
		got, err := snapshotv2.Unmarshal(b)
		if err != nil || got.State.String() != s.State.String() || got.Data != s.Data {
			t.Errorf("attempt %d restored as %+v, err %v", tc.attempt, got, err)
		}
	}
}

func TestRejectInvalidSnapshot(t *testing.T) {
	s, _ := upload.Start()
	b, err := snapshotv2.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, value string }{
		{"version", "3"}, {"control", "null"}, {"part", "null"}, {"attemptLow", "-1"},
		{"attemptHigh", "4294967296"}, {"attemptHigh", "null"}, {"attemptLow", ""},
	} {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(b, &fields); err != nil {
			t.Fatal(err)
		}
		if tc.value == "" {
			delete(fields, tc.key)
		} else {
			fields[tc.key] = json.RawMessage(tc.value)
		}
		bad, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := snapshotv2.Unmarshal(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	if _, err := snapshotv2.Migrate(b); err == nil {
		t.Error("accepted v2 bytes as legacy")
	}
}

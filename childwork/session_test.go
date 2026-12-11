package childwork

import (
	"encoding/json"
	"math"
	"slices"
	"testing"

	model "github.com/franchb/lean-go-fsm/childwork/machine"
)

func TestFailureOnlyAdvancesItsOwningInstance(t *testing.T) {
	s, _ := New("a").Begin()
	other := Result{Key: Key{Instance: "b", Attempt: s.Attempt}}
	if next, effects := s.Report(other); next != s || len(effects) != 0 {
		t.Fatalf("another instance's failure = %+v, %v", next, effects)
	}
	own := Result{Key: Key{Instance: "a", Attempt: s.Attempt}}
	failed, effects := s.Report(own)
	want := []Intent{
		{Key: own.Key, Action: model.ActionCancelChild().String()},
		{Key: own.Key, Action: model.ActionParentFailed().String()},
	}
	if failed.State != model.StateFailed() || !slices.Equal(effects, want) {
		t.Fatalf("matching failure = %+v, %v", failed, effects)
	}
	retry, _ := failed.Begin()
	if next, effects := retry.Report(own); retry.Attempt != 2 || next != retry || len(effects) != 0 {
		t.Fatalf("old failure after retry = %+v, %v", next, effects)
	}
}

func TestRestoreRequiresControlStateAndCounter(t *testing.T) {
	s, _ := New("a").Begin()
	for _, raw := range []string{
		`{}`,
		`{"instance":"a","state":{"version":1,"machine":"ChildWork","state":"ChildWork.State.Running"}}`,
		`{"instance":"a","state":{"version":1,"machine":"ChildWork","state":"ChildWork.State.Running"},"attempt":0}`,
	} {
		copy := s
		if err := json.Unmarshal([]byte(raw), &copy); err == nil || copy != s {
			t.Fatalf("restoring %s = %+v, %v", raw, copy, err)
		}
	}
	s.Attempt = math.MaxUint64 - 1
	idle, _ := s.Cancel()
	last, started := idle.Begin()
	if last.Attempt != math.MaxUint64 || len(started) != 1 || started[0].Attempt != math.MaxUint64 {
		t.Fatalf("last admission = %+v, %v", last, started)
	}
	idle, _ = last.Cancel()
	if next, effects := idle.Begin(); next != idle || len(effects) != 0 {
		t.Fatalf("exhausted attempt counter = %+v, %v", next, effects)
	}
}

func TestRestoreLegacyScanAndValidateProgress(t *testing.T) {
	legacy := `{"instance":"scan","state":{"version":1,"machine":"ChildWork","state":"ChildWork.State.Running"},"attempt":8}`
	var s Session
	if err := json.Unmarshal([]byte(legacy), &s); err != nil || s.Progress != (Progress{}) {
		t.Fatalf("legacy session: %+v, %v", s, err)
	}
	for _, raw := range []string{`{"sequence":1}`, `{"completed":50}`, `{"sequence":0,"completed":50}`} {
		wire := legacy[:len(legacy)-1] + `,"progress":` + raw + "}"
		prior := s
		if err := json.Unmarshal([]byte(wire), &s); err == nil || s != prior {
			t.Fatalf("accepted partial progress %s: %+v, %v", raw, s, err)
		}
	}
}

func TestPersistedOwnerRetainsIdentity(t *testing.T) {
	if _, err := json.Marshal(New(string([]byte{0xff}))); err == nil {
		t.Fatal("accepted a lossy owner ID")
	}
	s := New("scan/文")
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var next Session
	if err := json.Unmarshal(b, &next); err != nil || next != s {
		t.Fatal(next, err)
	}
}

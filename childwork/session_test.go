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

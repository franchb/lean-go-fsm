package fsmtest

import (
	"math"
	"strings"
	"sync"
	"testing"
)

type counterAdapter = TypedAdapter[uint64, uint64, int]
type counterObs = TypedObservation[uint64, int]

func counter() counterAdapter {
	var mu sync.Mutex
	got := counterObs{State: "ready"}
	ids := map[string]bool{}
	return counterAdapter{
		Send: func(id string, n uint64) (bool, string, error) {
			mu.Lock()
			defer mu.Unlock()
			ids[id] = true
			if n == 0 {
				return false, "closed", nil
			}
			got = counterObs{State: "done", Data: n, Effects: []int{2, 1}}
			return true, "none", nil
		},
		Observe:     func() (counterObs, error) { return got, nil },
		CommitCount: func() (int, error) { return len(ids), nil },
		Restart:     func() error { return nil }, Reference: counter,
	}
}

func TestTypedRaceDiagnostics(t *testing.T) {
	s, err := ParseTyped([]byte(edge))
	if err != nil {
		t.Fatal(err)
	}
	if err := ReplayTyped(s, counter, RestartAndRetry(), ConcurrentCommands(), ConcurrentRetries()); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		opt   Option
		fault func(*counterAdapter)
		want  string
	}{
		{RestartAndRetry(), func(a *counterAdapter) { a.Restart = nil }, "missing Restart"},
		{ConcurrentRetries(), func(a *counterAdapter) { a.CommitCount = func() (int, error) { return 2, nil } }, "commit count"},
		{ConcurrentCommands(), func(a *counterAdapter) {
			a.Reference = func() counterAdapter {
				ref := counter()
				ref.Send = func(_ string, n uint64) (bool, string, error) { return n != math.MaxUint64, "broken", nil }
				return ref
			}
		}, "no serial order"},
	} {
		err := ReplayTyped(s, func() counterAdapter { a := counter(); tc.fault(&a); return a }, tc.opt)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatal(tc.want, err)
		}
	}
}

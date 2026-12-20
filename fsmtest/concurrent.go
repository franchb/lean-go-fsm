package fsmtest

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
)

type call struct {
	event      string
	accepted   bool
	err        error
	start, end uint32
}

// Replay stops before the last row and races its event against second.
// A v3 trace already contains both events, so only replay the setup prefix.
func (s *Spec) concurrentCases(name string, trace []row, run func(string, []row, string, bool)) {
	if s.commands == 2 {
		last := len(trace) - 1
		run("concurrent/"+name, trace[:last], trace[last].Event, false)
		return
	}
	for _, e := range s.events {
		run("concurrent/"+name+"/"+e, trace, e, false)
	}
}

// The two calls can overlap or one may finish before the other starts.
// Compare the results by caller, even when the second caller committed first.
func (s *Spec) race(h Adapter, before Observation, a, b string) error {
	calls := [2]call{{event: a}, {event: b}}
	var tick atomic.Uint32
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range calls {
		wg.Go(func() {
			<-start
			c := &calls[i]
			c.start = tick.Add(1)
			c.accepted, c.err = h.Send(fmt.Sprintf("race-%d", i), c.event)
			c.end = tick.Add(1)
		})
	}
	close(start)
	wg.Wait()
	for i, c := range calls {
		if c.err != nil {
			return fmt.Errorf("command %d %s: %w", i, c.event, c.err)
		}
	}
	got, err := h.Observe()
	if err != nil {
		return fmt.Errorf("observe concurrent result: %w", err)
	}
	if s.matches(before, got, calls[0], calls[1]) || s.matches(before, got, calls[1], calls[0]) {
		return nil
	}
	return fmt.Errorf("no serial order from %s: %s accepted=%t, %s accepted=%t, state=%s actions=%v",
		before.State, a, calls[0].accepted, b, calls[1].accepted, got.State, got.Actions)
}

func (s *Spec) matches(before, got Observation, first, second call) bool {
	if second.end < first.start {
		return false
	}
	a := s.table[key{before.State, first.event}]
	b := s.table[key{a.Target, second.event}]
	return first.accepted == *a.Enabled && second.accepted == *b.Enabled && got.State == b.Target &&
		slices.Equal(got.Actions, slices.Concat(before.Actions, a.Actions, b.Actions))
}

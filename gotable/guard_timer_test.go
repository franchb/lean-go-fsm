package gotable

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/deadline"
)

type guardedTimers = GuardedChart[string, string, string, uint8]

func timedUpload() guardedTimers {
	type rule = TupleRule[string, string, string, uint8]
	return guardedTimers{
		Name: "Upload", Initial: "active",
		Nodes: []Node[string, string]{
			{ID: "active", Initial: "attempt"}, {ID: "attempt", Parent: "active"}, {ID: "failed", Entry: []string{"notify"}},
		},
		Actions: []string{"arm", "cancel", "open", "close", "notify", "record"},
		Fields:  []string{"part"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}, {2}},
		Inputs: []Tuple[string, uint8]{
			{"ack", []uint8{1}}, {"ack", []uint8{2}}, {"retry", []uint8{1}},
			{"again", []uint8{0}}, {"short", []uint8{0}}, {"long", []uint8{0}},
		},
		Handlers: []GuardedHandler[string, string, string, uint8]{
			{TupleRule: rule{Source: "attempt", Event: "ack", When: []Compare{Equal}, Refuse: true}},
			{TupleRule: rule{Source: "active", Event: "ack", When: []Compare{Any}, Set: []Assignment[uint8]{{Op: StorePayload}}, Actions: []string{"record"}}, Stay: true},
			{TupleRule: rule{Source: "attempt", Event: "retry", When: []Compare{Any}, Target: "attempt"}},
			{TupleRule: rule{Source: "failed", Event: "again", When: []Compare{Any}, Target: "active"}},
		},
		Timers: []TimerSpec{
			{Owner: "attempt", Target: "attempt", Arm: "arm", Cancel: "cancel", Timeout: "short", Delay: 5},
			{Owner: "active", Target: "failed", Arm: "open", Cancel: "close", Timeout: "long", Delay: 10},
		},
	}
}

func timerDocument(t *testing.T, c guardedTimers) string {
	t.Helper()
	tab, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	return testDocument(t, tab)
}

func TestGuardedTimers(t *testing.T) {
	chart := timedUpload()
	doc := timerDocument(t, chart)
	if len(chart.Nodes[0].Entry) != 0 || chart.Timers[0].Timeout != "short" {
		t.Fatal("flatten mutated the original chart")
	}
	m, startup, err := StartTimedChart(doc, "upload", 10)
	if err != nil || !slices.Equal(startup, []string{"open", "arm"}) {
		t.Fatal(startup, err)
	}
	pending := func(event string, activation, due uint64) deadline.Token {
		t.Helper()
		token, at, ok := m.Pending(event)
		if !ok || token.Activation != activation || at != due {
			t.Fatal(event, token, at)
		}
		return token
	}
	save := func() []byte {
		t.Helper()
		b, err := m.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	restore := func() {
		t.Helper()
		checkpoint := save()
		m, err = RestoreTimedChart(doc, "upload", checkpoint)
		if err != nil || !bytes.Equal(checkpoint, save()) {
			t.Fatal("restore", err)
		}
	}
	silent := func(token deadline.Token, now uint64) {
		t.Helper()
		before := save()
		d, err := m.Deliver(token, now)
		if err != nil || d.Handled || len(d.Actions) != 0 || d.State != m.State() || !bytes.Equal(before, save()) {
			t.Fatal(token, d, err)
		}
	}
	first := pending("shortV0", 1, 15)
	parent := pending("longV0", 1, 20)
	for _, e := range []string{"ackV1", "shortV0", "longV0"} {
		before := save()
		d, err := m.Dispatch(e, 11)
		if err != nil || d.Handled || len(d.Actions) != 0 || !bytes.Equal(before, save()) {
			t.Fatal(e, d, err)
		}
	}
	d, err := m.Dispatch("ackV2", 12)
	if err != nil || !d.Handled || d.State != "attemptV2" || !slices.Equal(d.Actions, []string{"record"}) {
		t.Fatal(d, err)
	}
	if pending("shortV0", 1, 15) != first || pending("longV0", 1, 20) != parent {
		t.Fatal("data update replaced timer")
	}
	d, err = m.Dispatch("retryV1", 13)
	if err != nil || d.State != "attemptV2" || !slices.Equal(d.Actions, []string{"cancel", "arm"}) {
		t.Fatal(d, err)
	}
	restore()
	second := pending("shortV0", 2, 18)
	if first.Owner != second.Owner || pending("longV0", 1, 20) != parent {
		t.Fatal("wrong activation changed")
	}
	silent(first, 15)
	silent(second, 17)
	foreign := second
	foreign.Owner += "other"
	silent(foreign, 18)
	d, err = m.Deliver(second, 18)
	if err != nil || !d.Handled || d.State != "attemptV2" || !slices.Equal(d.Actions, []string{"cancel", "arm"}) {
		t.Fatal(d, err)
	}
	silent(second, 18)
	third := pending("shortV0", 3, 23)
	d, err = m.Deliver(parent, 20)
	if err != nil || !d.Handled || d.State != "failedV2" || !slices.Equal(d.Actions, []string{"cancel", "close", "notify"}) {
		t.Fatal(d, err)
	}
	if _, _, ok := m.Pending("shortV0"); ok {
		t.Fatal("child still pending")
	}
	restore() // inactive clocks must retain the high-water marks
	d, err = m.Dispatch("againV0", 22)
	if err != nil || d.State != "attemptV2" || !slices.Equal(d.Actions, []string{"open", "arm"}) {
		t.Fatal(d, err)
	}
	silent(third, 23)
	silent(parent, 23)
	pending("shortV0", 4, 27)
	pending("longV0", 2, 32)
}

func TestGuardedTimerRollbackAndRestore(t *testing.T) {
	doc := timerDocument(t, timedUpload())
	if _, _, err := StartTimedChart(doc, "id", math.MaxUint64-5); !errors.Is(err, deadline.ErrExhausted) {
		t.Fatal(err)
	}
	m, _, err := StartTimedChart(doc, "id", 0)
	if err != nil {
		t.Fatal(err)
	}
	token, _, ok := m.Pending("shortV0")
	if !ok {
		t.Fatal(token)
	}
	checkpoint, err := m.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range []func() (Decision[string, string], error){
		func() (Decision[string, string], error) { return m.Dispatch("retryV1", math.MaxUint64) },
		func() (Decision[string, string], error) { return m.Deliver(token, math.MaxUint64) },
	} {
		d, err := fn()
		if !errors.Is(err, deadline.ErrExhausted) || d.Handled || len(d.Actions) != 0 || d.State != "attemptV1" {
			t.Fatal(d, err)
		}
		if raw, err := m.Checkpoint(); err != nil || !bytes.Equal(raw, checkpoint) {
			t.Fatal("partial write", err)
		}
	}
	for _, tc := range []struct {
		model, id string
		raw       []byte
	}{
		{doc, "foreign", checkpoint}, {doc + " ", "id", checkpoint}, {doc, "id", checkpoint[:len(checkpoint)-1]},
	} {
		if _, err := RestoreTimedChart(tc.model, tc.id, tc.raw); !errors.Is(err, ErrCheckpoint) {
			t.Fatal(err)
		}
	}
	for _, mutate := range []func(*timerSnapshot){
		func(s *timerSnapshot) { s.State = "failedV1" },
		func(s *timerSnapshot) { s.State = "unknown" },
		func(s *timerSnapshot) { s.Clocks = s.Clocks[:1] },
		func(s *timerSnapshot) { s.Clocks[0], s.Clocks[1] = s.Clocks[1], s.Clocks[0] },
		func(s *timerSnapshot) { s.Invocation = 1 },
	} {
		s := m.saved
		s.Clocks = slices.Clone(s.Clocks)
		mutate(&s)
		raw, err := s.checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := RestoreTimedChart(doc, "id", raw); !errors.Is(err, ErrCheckpoint) {
			t.Fatal("accepted inconsistent snapshot", err)
		}
	}
}

func TestGuardedTimerValidation(t *testing.T) {
	for name, mutate := range map[string]func(*guardedTimers){
		"unknown owner":         func(c *guardedTimers) { c.Timers[0].Owner = "missing" },
		"unknown target":        func(c *guardedTimers) { c.Timers[0].Target = "missing" },
		"unknown timeout":       func(c *guardedTimers) { c.Timers[0].Timeout = "missing" },
		"ambiguous timeout":     func(c *guardedTimers) { c.Timers[0].Timeout = "ack" },
		"duplicate timeout":     func(c *guardedTimers) { c.Timers[1].Timeout = "short" },
		"duplicate marker":      func(c *guardedTimers) { c.Timers[1].Arm = "cancel" },
		"misplaced marker":      func(c *guardedTimers) { c.Nodes[2].Exit = []string{"cancel"} },
		"stay emits marker":     func(c *guardedTimers) { c.Handlers[1].Actions = []string{"open"} },
		"child shadows timeout": func(c *guardedTimers) { c.Handlers[2].Event = "long" },
	} {
		t.Run(name, func(t *testing.T) {
			c := timedUpload()
			mutate(&c)
			if _, err := c.Flatten(); err == nil {
				t.Fatal("accepted invalid timer")
			}
		})
	}
	doc := timerDocument(t, timedUpload())
	for name, mutate := range map[string]func(*Layout){
		"unconditional only": func(l *Layout) { l.Guards.Rules[4].When[0] = Less },
		"field update":       func(l *Layout) { l.Guards.Rules[4].Set = []Assignment[uint64]{{Op: Keep}} },
		"foreign rule":       func(l *Layout) { l.Guards.Rules[4].Source = "failed" },
		"renamed input":      func(l *Layout) { l.Timers[0].Timeout = "ackV1" },
		"unknown label":      func(l *Layout) { l.Timers[0].Timeout = "wrongV0" },
		"missing owner":      func(l *Layout) { l.Timers[0].Owner = "missing" },
		"missing rule":       func(l *Layout) { l.Guards.Rules = l.Guards.Rules[:5] },
		"unguarded handler": func(l *Layout) {
			l.Handlers = []Handler[string, string, string]{{Source: "failed", Event: "shortV0", Target: "active"}}
		},
	} {
		t.Run("import "+name, func(t *testing.T) {
			var v document
			if err := json.Unmarshal([]byte(doc), &v); err != nil {
				t.Fatal(err)
			}
			mutate(v.Hierarchy)
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Read(bytes.NewReader(b)); err == nil {
				t.Fatal("accepted invalid import")
			}
		})
	}
}

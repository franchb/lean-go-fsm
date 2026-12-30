package upload_test

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	m "example.org/guard-internal/machine"
	"example.org/guard-internal/upload"
	"github.com/franchb/lean-go-fsm/gotable"
)

type call struct {
	name string
	args upload.Arguments
}

type handlers []call

func (h *handlers) record(name string, args upload.Arguments) error {
	*h = append(*h, call{name, args})
	return nil
}

func (h *handlers) Open(_ context.Context, a upload.Arguments) error   { return h.record("open", a) }
func (h *handlers) Close(_ context.Context, a upload.Arguments) error  { return h.record("close", a) }
func (h *handlers) Begin(_ context.Context, a upload.Arguments) error  { return h.record("begin", a) }
func (h *handlers) Cancel(_ context.Context, a upload.Arguments) error { return h.record("cancel", a) }
func (h *handlers) Record(_ context.Context, a upload.Arguments) error { return h.record("record", a) }

func TestRetryRetainsSession(t *testing.T) {
	raw, err := os.ReadFile("chart.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	chart, startup, err := gotable.StartTimedChart(doc, "upload", 100)
	if err != nil || !slices.Equal(startup, []string{"open", "begin"}) {
		t.Fatal(startup, err)
	}
	session, deadline, ok := chart.Pending("longV0")
	if !ok || deadline != 110 {
		t.Fatal(session, deadline)
	}
	first, due, ok := chart.Pending("shortV0")
	if !ok || due != 108 {
		t.Fatal(first, due)
	}
	var h handlers
	refuse := func(state m.State, id string, attempt uint8, event string, now uint64) {
		t.Helper()
		before, err := chart.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		calls := len(h)
		d, p, err := upload.Stage(t.Context(), "upload", id, state, upload.Retry{Attempt: attempt}, &h)
		if err != nil || d.Handled || d.State != state || len(d.Actions)+len(p.Arguments) != 0 || len(h) != calls {
			t.Fatal("child refusal fell through to session", d, p, h, err)
		}
		out, err := chart.Dispatch(event, now)
		if err != nil || out.Handled || len(out.Actions) != 0 {
			t.Fatal(out, err)
		}
		after, err := chart.Checkpoint()
		if err != nil || !slices.Equal(before, after) {
			t.Fatal("refusal changed state or clocks", err)
		}
	}

	refuse(m.Initial(), "stale", 1, "retryV1", 101)
	d, _, err := upload.Stage(t.Context(), "upload", "retry", m.Initial(), upload.Retry{Attempt: 2}, &h)
	args := upload.Arguments{Old: 1, Next: 2}
	if err != nil || !d.Handled || d.State != m.StateSendingV2() ||
		!slices.Equal(d.Actions, []m.Action{m.ActionCancel(), m.ActionRecord(), m.ActionBegin()}) ||
		!slices.Equal(h, handlers{{"cancel", args}, {"record", args}, {"begin", args}}) {
		t.Fatal(d, h, err)
	}
	out, err := chart.Dispatch("retryV2", 104)
	if err != nil || !out.Handled || out.State != "sendingV2" ||
		!slices.Equal(out.Actions, []string{"cancel", "record", "begin"}) {
		t.Fatal(out, err)
	}
	refuse(d.State, "duplicate", 2, "retryV2", 105)
	checkpoint, err := chart.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	chart, err = gotable.RestoreTimedChart(doc, "upload", checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if token, at, ok := chart.Pending("longV0"); !ok || token != session || at != deadline {
		t.Fatal("reopened session", token, at)
	}
	second, at, ok := chart.Pending("shortV0")
	if !ok || second.Activation != first.Activation+1 || second.Owner != first.Owner || at != 112 {
		t.Fatal("attempt did not restart", second, at)
	}
	out, err = chart.Deliver(first, due)
	if err != nil || out.Handled || len(out.Actions) != 0 || out.State != "sendingV2" {
		t.Fatal("accepted obsolete attempt", out, err)
	}
	if token, tick, ok := chart.Pending("shortV0"); !ok || token != second || tick != at {
		t.Fatal("stale callback changed current attempt", token, tick)
	}
	// The session history was empty through retry. Only the actual exit saves sending.
	out, err = chart.Deliver(session, deadline)
	if err != nil || !out.Handled || !slices.Equal(out.Actions, []string{"cancel", "close"}) {
		t.Fatal("lost original session deadline", out, err)
	}
	table, err := gotable.Read(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	layout := table.Hierarchy
	cfg := layout.Configs[slices.Index(table.States, out.State)]
	if cfg.Leaf != "expired" || cfg.Memory[layout.Slots["session"]] != "sending" || !slices.Equal(cfg.Data, []uint64{2}) {
		t.Fatal(cfg)
	}
}

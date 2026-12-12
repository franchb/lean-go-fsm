package consumer_test

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/migration"
)

func readerBinary(t *testing.T, version string) migration.Replay {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "read")
	if b, err := exec.Command("go", "build", "-ldflags", "-X main.version="+version, "-o", binary, "./compat").CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	return func(checkpoint []byte, journal []string) ([]migration.View, error) {
		request, err := json.Marshal(struct {
			Snapshot []byte
			Journal  []string
		}{checkpoint, journal})
		if err != nil {
			return nil, err
		}
		cmd := exec.CommandContext(t.Context(), binary)
		cmd.Stdin = bytes.NewReader(request)
		raw, err := cmd.Output()
		if err != nil {
			return nil, err
		}
		var views []migration.View
		err = json.Unmarshal(raw, &views)
		return views, err
	}
}

func TestWorkflowCompatibility(t *testing.T) {
	old := []byte(`{"schema":"lean-go-fsm/table/v1","machine":"Job","states":["Job.State.Waiting","Job.State.Sent"],"initial":"Job.State.Waiting","events":["Job.Event.Send"],"actions":["Job.Action.Send"],"transitions":[{"source":"Job.State.Waiting","event":"Job.Event.Send","target":"Job.State.Sent","actions":["Job.Action.Send"]}]}`)
	next := bytes.ReplaceAll(old, []byte("Waiting"), []byte("Pending"))
	renames := []byte(`[["Job.State.Waiting","Job.State.Pending"]]`)
	v := migration.View{State: "Job.State.Waiting", Version: 3, Pending: []string{"four"}, Receipts: []string{"three/ok"}, Intents: []string{"three/send"}, Timers: []migration.Timer{
		{Owner: "job", Name: "a", Due: 40, Activation: 1, Generation: 4},
		{Owner: "job", Name: "b", Due: 40, Activation: 1, Generation: 5},
	}}
	checkpoint, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	ops := []string{"consume", "expire", "expire"}
	oldRun := readerBinary(t, "old")
	candidate := readerBinary(t, "new")
	review := func(table, saved []byte, run migration.Replay) migration.Report {
		return migration.Review(old, table, renames, saved, ops, oldRun, run)
	}
	good := review(next, checkpoint, candidate)
	if good.Finite.Status != migration.Match || good.Finite.Compared != 2 || good.History.Status != migration.Match || good.History.Compared != 4 {
		t.Fatal(good)
	}
	for _, tc := range []struct {
		version, field string
		cut            int
	}{{"timer", "timers", 0}, {"reply", "receipts", 1}} {
		got := review(next, checkpoint, readerBinary(t, tc.version))
		if got.Finite.Status != migration.Match || got.History.Status != migration.Changed || got.History.Detail != tc.field || got.History.Cut != tc.cut {
			t.Fatal(got)
		}
	}
	changed := bytes.Replace(next, []byte(`"target":"Job.State.Sent"`), []byte(`"target":"Job.State.Pending"`), 1)
	if r := review(changed, checkpoint, candidate); r.Finite.Status != migration.Changed || !strings.Contains(r.Finite.Detail, "Waiting/Job.Event.Send") {
		t.Fatal(r)
	}
	if r := review(next, []byte("invalid"), candidate); r.History.Status != migration.Unsupported || r.Finite.Status != migration.Match {
		t.Fatal(r)
	}
	if r := review(next, checkpoint, nil); r.History.Status != migration.Unsupported {
		t.Fatal(r)
	}
}

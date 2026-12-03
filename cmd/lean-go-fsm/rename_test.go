package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiffWithReviewedRename(t *testing.T) {
	dir := t.TempDir()
	old, next := graphFixture(), graphFixture()
	next.Initial = "Demo.State.Suspended"
	next.States[0] = next.Initial
	for i := range next.Transitions {
		next.Transitions[i].Source = next.Initial
	}
	next.Transitions[1].Target = next.Initial
	next.Transitions[0].Actions = []string{"Demo.Action.A"}
	for name, value := range map[string]any{"old": old, "new": next, "map": [][]string{{old.Initial, next.Initial}}, "invalid": [][]string{}} {
		b, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var out, diagnostics bytes.Buffer
	args := []string{"--check-snapshots", "--renames", filepath.Join(dir, "map"), filepath.Join(dir, "old"), filepath.Join(dir, "new")}
	code := runDiff(args, &out, &diagnostics)
	if code != 0 || !strings.Contains(out.String(), `rename state "Demo.State.Paused" -> "Demo.State.Suspended"`) ||
		!strings.Contains(out.String(), `actions "Demo.State.Suspended" on "Demo.Event.Resume"`) || strings.Contains(out.String(), "handler ") {
		t.Fatalf("exit %d: %s %s", code, out.String(), diagnostics.String())
	}
	args[2] = filepath.Join(dir, "invalid")
	out.Reset()
	if code := runDiff(args, &out, &diagnostics); code != 1 || out.Len() != 0 {
		t.Fatalf("incomplete map: exit %d output %q", code, out.String())
	}
}

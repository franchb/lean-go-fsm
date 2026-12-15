package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"github.com/franchb/lean-go-fsm/gotable"
	"os"
	"path/filepath"
	"testing"
)

func TestCoverageCLI(t *testing.T) {
	table := gotable.Table[string, string, string]{Name: "Gap", Initial: "a", States: []string{"a"}, Events: []string{"noop", "reject"}, Actions: []string{"write"},
		Rows: []gotable.Row[string, string, string]{{Source: "a", Event: "noop", Target: "a"}}, Properties: []gotable.Property{gotable.RequiresBefore("write", "reject")}}
	path := filepath.Join(t.TempDir(), "fixture.json")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := table.Write(f); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := reportCoverage(path, true, &out); !errors.Is(err, gotable.ErrUncovered) {
		t.Fatal(err)
	}
	var r gotable.CoverageReport
	if err := json.Unmarshal(out.Bytes(), &r); err != nil || len(r.Vacuous) != 2 || !r.Events[0].Reachable || r.Events[1].Reachable {
		t.Fatal(r, err)
	}
}

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/franchb/lean-go-fsm/replay"
)

func TestTypedWitnessCLI(t *testing.T) {
	dir := t.TempDir()
	write := func(name string) string {
		path := filepath.Join(dir, name)
		table, err := replay.ExploreTyped(0, []uint64{18446744073709551615}, 2,
			func(int) (string, int) { return "public", 1 },
			func(state int, input uint64) (int, bool, string, []string, error) {
				if state == 0 {
					return 1, true, "", nil, nil
				}
				return 1, false, name, nil, nil
			})
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(table)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	a, b := write("old"), write("new")
	var out, diagnostic bytes.Buffer
	if status := runDiff([]string{"--typed", a, b}, &out, &diagnostic); status != 0 {
		t.Fatal(status, diagnostic.String())
	}
	var result replay.TypedWitness
	if err := json.Unmarshal(out.Bytes(), &result); err != nil || !result.Found || len(result.Inputs) != 2 || string(result.Inputs[0]) != "18446744073709551615" || *result.New.Reason != "new" {
		t.Fatal(out.String(), err)
	}
	out.Reset()
	if status := runDiff([]string{"--typed", "--check-snapshots", a, b}, &out, &diagnostic); status != 2 || out.Len() != 0 {
		t.Fatal(status)
	}
}

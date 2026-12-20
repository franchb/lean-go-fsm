package protoenum_test

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest/protoenum"
)

type Status int32

func (s Status) String() string {
	return map[Status]string{0: "NONE", -2: "BUSY", 9: "DONE"}[s]
}

func TestGenerate(t *testing.T) {
	names := map[string]int32{"NONE": 0, "BUSY": -2, "ACTIVE": -2, "DONE": 9}
	values := []protoenum.Value{
		{Name: "NONE", Number: 0, Unspecified: true},
		{Name: "BUSY", Number: -2, Symbol: "Running"},
		{Name: "ACTIVE", Number: -2, Symbol: "Running"},
		{Name: "DONE", Number: 9, Symbol: "Déjà \"confirmé\""},
	}
	generate := protoenum.Generate[Status]
	src, err := generate("adapter", names, values)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(src, []byte("case -2:")) != 1 || !bytes.Contains(src, []byte("return -2, nil")) {
		t.Fatalf("expected one wire case and a reverse mapping for aliases:\n%s", src)
	}
	reversed := slices.Clone(values)
	slices.Reverse(reversed)
	if other, err := generate("adapter", names, reversed); err != nil || !bytes.Equal(src, other) {
		t.Fatalf("output changed with declaration order: %v\n%s", err, other)
	}
	for _, tt := range []struct {
		name   string
		change func(map[string]int32, []protoenum.Value)
		want   string
	}{
		{"new number", func(m map[string]int32, _ []protoenum.Value) { m["NEW"] = 7 }, "unmapped names: NEW"},
		{"new alias", func(m map[string]int32, _ []protoenum.Value) { m["MORE"] = 9 }, "unmapped names: MORE"},
		{"retired", func(m map[string]int32, _ []protoenum.Value) { delete(m, "DONE") }, "unknown name"},
		{"renumbered", func(m map[string]int32, _ []protoenum.Value) { m["DONE"] = 10 }, "changed number"},
		{"repeated", func(_ map[string]int32, v []protoenum.Value) { v[2] = v[1] }, "duplicate declaration"},
		{"no policy", func(_ map[string]int32, v []protoenum.Value) { v[0].Unspecified = false }, "either"},
		{"both policies", func(_ map[string]int32, v []protoenum.Value) { v[0].Symbol = "Start" }, "either"},
		{"conflicting alias", func(_ map[string]int32, v []protoenum.Value) { v[2].Symbol = "Stopped" }, "aliases"},
		{"ambiguous", func(_ map[string]int32, v []protoenum.Value) { v[3].Symbol = "Running" }, "maps to both"},
		{"wrong table", func(m map[string]int32, v []protoenum.Value) {
			delete(m, "DONE")
			m["OTHER"], v[3].Name = 9, "OTHER"
		}, "inconsistent"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m, v := maps.Clone(names), slices.Clone(values)
			tt.change(m, v)
			src, err := generate("adapter", m, v)
			if err == nil || !strings.Contains(err.Error(), tt.want) || len(src) != 0 {
				t.Fatalf("expected error containing %q and no output, got %v\n%s", tt.want, err, src)
			}
		})
	}
}

func TestExplicitZero(t *testing.T) {
	// An application may use zero for a real event.
	names := map[string]int32{"NONE": 0}
	src, err := protoenum.Generate[Status]("adapter", names, []protoenum.Value{{Name: "NONE", Number: 0, Symbol: "Clear"}})
	if err != nil || !bytes.Contains(src, []byte("return \"Clear\", nil")) {
		t.Fatalf("mapped zero: %v\n%s", err, src)
	}
}

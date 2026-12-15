package gotable

import (
	"bytes"
	"strings"
	"testing"
)

type label string

func (label) MarshalJSON() ([]byte, error) { return []byte(`"changed"`), nil }

func TestTypedTable(t *testing.T) {
	spec := Table[label, label, label]{Name: "Example", States: []label{"ready", "done"}, Events: []label{"go", "stop"}, Actions: []label{"emit"}, Initial: "ready", Startup: []label{"emit"},
		Rows: []Row[label, label, label]{{"ready", "go", "done", []label{"emit"}}, {"done", "go", "done", nil}}}
	ref, err := spec.Compile()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := spec.Write(&b); err != nil {
		t.Fatal(err)
	}
	d, err := Read(&b)
	if err != nil || d.Initial != "ready" || d.Rows[0].Target != "done" || d.Module() != "GoExample" {
		t.Fatal(d, err)
	}
	spec.Startup[0] = "changed"
	spec.Rows[0].Actions[0] = "changed"
	_, start := ref.Start()
	if start[0] != "emit" {
		t.Fatal(start)
	}
	start[0] = "changed"
	if _, v := ref.Start(); v[0] != "emit" {
		t.Fatal(v)
	}
	dst, effects, ok := ref.Step("ready", "go")
	if !ok || dst != "done" || effects[0] != "emit" {
		t.Fatal(dst, effects, ok)
	}
	effects[0] = "changed"
	if _, v, _ := ref.Step("ready", "go"); v[0] != "emit" {
		t.Fatal(v)
	}
	if _, _, ok := ref.Step("done", "go"); !ok {
		t.Fatal("silent loop disabled")
	}
	if _, _, ok := ref.Step("done", "stop"); ok {
		t.Fatal("unexpected row")
	}
}

func TestTableRejectsInvalidDeclarations(t *testing.T) {
	type table = Table[string, string, string]
	type row = Row[string, string, string]
	for _, corrupt := range []func(*table){
		func(s *table) { s.Name = "../unsafe" },
		func(s *table) { s.Initial = "missing" },
		func(s *table) { s.Startup = []string{"missing"} },
		func(s *table) { s.Rows[0].Actions = []string{"missing"} },
		func(s *table) { s.Rows[0].Target = "other" },
		func(s *table) { s.Rows[0].Event = "stop" },
		func(s *table) { s.Events = append(s.Events, "go") },
		func(s *table) { s.Rows = append(s.Rows, s.Rows[0]) },
		func(s *table) { s.States = []string{"\xff"} },
	} {
		s := table{Name: "Example", Initial: "ready", States: []string{"ready"}, Events: []string{"go"}, Rows: []row{{"ready", "go", "ready", nil}}}
		corrupt(&s)
		var out bytes.Buffer
		if err := s.Write(&out); err == nil || out.Len() != 0 {
			t.Fatal("invalid table exported", s)
		}
	}
	if _, err := Read(strings.NewReader(`{"schema":"unknown"}`)); err == nil {
		t.Fatal("accepted wrong schema")
	}
}

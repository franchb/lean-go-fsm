package gotable

import (
	"bytes"
	"slices"
	"testing"
)

func TestParallelPriority(t *testing.T) {
	type R = Region[string, string, string]
	region := func(name string) R {
		return R{Name: name, States: []string{"off", "on"}, Initial: "off", Final: "on", Rows: []Proposal[string, string, string]{{"off", "go", "on", "token", []string{name}}}}
	}
	p := Parallel[string, string, string]{Name: "Join", Events: []string{"go"}, Actions: []string{"A", "B", "all"}, Complete: "all", Regions: []R{region("A"), region("B")}}
	for range 2 {
		tab, err := p.Table()
		if err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		if err := tab.Write(&b); err != nil {
			t.Fatal(err)
		}
		decoded, err := Read(&b)
		if err != nil {
			t.Fatal(err)
		}
		m, err := decoded.Compile()
		if err != nil {
			t.Fatal(err)
		}
		half, a, ok := m.Step(tab.Initial, "go")
		if !ok || !slices.Equal(a, []string{p.Regions[0].Name}) {
			t.Fatal(half, a)
		}
		_, a, ok = m.Step(half, "go")
		if !ok || !slices.Equal(a, []string{p.Regions[1].Name, "all"}) {
			t.Fatal(a)
		}
		slices.Reverse(p.Regions)
	}
	for _, change := range []func(*R){
		func(r *R) { r.Rows[0].Source = r.Final },
		func(r *R) { r.Rows[0].Actions = []string{"all"} },
		func(r *R) { r.Rows = append(r.Rows, r.Rows[0]) },
		func(r *R) { r.Name = "B" },
	} {
		p.Regions[0] = region("A")
		change(&p.Regions[0])
		if _, err := p.Table(); err == nil {
			t.Fatal("invalid region")
		}
	}
}

func TestParallelSilentClaim(t *testing.T) {
	type proposal = Proposal[string, string, string]
	idle := Region[string, string, string]{Name: "Lock", States: []string{"a", "b"}, Initial: "a", Final: "b", Rows: []proposal{{"a", "tick", "a", "x", nil}}}
	other := Region[string, string, string]{Name: "Work", States: []string{"a", "b"}, Initial: "a", Final: "b", Rows: []proposal{{"a", "tick", "b", "x", nil}}}
	p := Parallel[string, string, string]{Name: "Silent", Events: []string{"tick", "miss"}, Actions: []string{"done"}, Complete: "done", Regions: []Region[string, string, string]{idle, other}}
	tab, err := p.Table()
	if err != nil {
		t.Fatal(err)
	}
	m, err := tab.Compile()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range p.Events {
		dst, a, ok := m.Step(tab.Initial, e)
		if dst != tab.Initial || len(a) != 0 || ok != (e == "tick") {
			t.Fatal(dst, a, ok)
		}
	}
}

package gotable

import (
	"bytes"
	"testing"
)

func TestRequestSlots(t *testing.T) {
	for _, ids := range [][]string{nil, {""}, {"a", "a"}, {"a", "b", "c", "d", "e", "f", "g"}} {
		if _, err := (Requests[string]{Name: "Inbox", IDs: ids}).Table(); err == nil {
			t.Fatal(ids)
		}
	}
	r := Requests[string]{Name: "Inbox", IDs: []string{"A", "B"}}
	tab, err := r.Table()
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
	if err != nil || len(tab.States) != 9 || len(tab.Events) != 6 {
		t.Fatal(err)
	}
	for _, s := range r.Configs() {
		for _, e := range r.Inputs() {
			dst, a, ok := m.Step(s.Label, e.Label)
			phase := s.Phases[e.Index]
			accepted := phase == "Fresh" && e.Operation == "request" || phase == "Pending" && e.Operation != "request"
			if ok != accepted || (!ok && (dst != s.Label || len(a) != 0)) || s.Label[5-e.Index] != dst[5-e.Index] {
				t.Fatal(s, e, dst, a)
			}
		}
	}
	decoded.Requests.IDs[0] = "Other"
	if _, err := decoded.Compile(); err == nil {
		t.Fatal("mismatched declaration")
	}
}

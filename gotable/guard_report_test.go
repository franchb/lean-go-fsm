package gotable

import (
	"bytes"
	"testing"
)

func TestReportGeneration(t *testing.T) {
	if _, err := (Table[string, string, string]{}).GuardReports(); err == nil {
		t.Fatal("ordinary table")
	}
	var b bytes.Buffer
	chart := GuardedChart[string, string, string, uint8]{Name: "A", Initial: "a", Fields: []string{"count"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}}, Inputs: []Tuple[string, uint8]{{"ping", []uint8{1}}}, Nodes: []Node[string, string]{{ID: "a"}}}
	if err := chart.WriteGuardTrace(&b, "for", "example.org/model"); err == nil || b.Len() != 0 {
		t.Fatal(err)
	}
	if err := chart.WriteGuardTrace(&b, "trace", "example.org/model"); err != nil || !bytes.Contains(b.Bytes(), []byte("unmatched")) {
		t.Fatal(err)
	}
}

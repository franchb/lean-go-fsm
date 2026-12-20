package gotable

import (
	"bytes"
	"strings"
	"testing"
)

func TestNamedIdentifiers(t *testing.T) {
	type Value = Tuple[string, uint8]
	c := TupleChart[string, string, string, uint8]{Name: "Gate", Fields: []string{"part", "Part"}, Initial: Value{"wait", []uint8{1, 2}},
		Configs: []Value{{"wait", []uint8{1, 2}}}, Inputs: []Value{{"ack", []uint8{1, 2}}},
		Rows: []TupleRule[string, string, string, uint8]{{Source: "wait", Event: "ack", Target: "wait", When: []Compare{Any, Any}}}}
	var buf bytes.Buffer
	if err := c.WriteNamed(&buf, "api", "example.org/model"); err == nil || buf.Len() != 0 {
		t.Fatal(err)
	}
	c.Fields = []string{"part", "attempt"}
	if err := c.WriteNamed(&buf, "api", "example.org/model"); err != nil || !strings.Contains(buf.String(), "type Ack Fields") {
		t.Fatal(err)
	}
	if err := c.WriteNamed(&buf, "for", "example.org/model"); err == nil {
		t.Fatal("keyword accepted")
	}
	c.Inputs[0].Kind = "input"
	c.Rows[0].Event = "input"
	if err := c.WriteNamed(&buf, "api", "example.org/model"); err == nil {
		t.Fatal("reserved name accepted")
	}
}

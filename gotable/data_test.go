package gotable

import (
	"bytes"
	"strings"
	"testing"
)

func TestDataChart(t *testing.T) {
	type value = Value[string, uint8]
	type rule = Guarded[string, string, string, uint8]
	c := DataChart[string, string, string, uint8]{Name: "Meter", Configs: []value{{"on", 1}, {"on", 2}}, Initial: value{"on", 1}, Inputs: []value{{"set", 1}, {"set", 2}},
		Rows: []rule{{Source: "on", Event: "set", When: Equal, Refuse: true}, {Source: "on", Event: "set", When: Different, Target: "on", Update: StorePayload}}}
	tab, err := c.Table()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	restored, err := Read(&b)
	if err != nil || restored.Data == nil || len(restored.Rows) != 2 {
		t.Fatal(restored, err)
	}
	restored.Rows[0].Target = restored.Initial
	if _, err := restored.Compile(); err == nil {
		t.Fatal("altered rows")
	}
	for _, test := range []struct {
		op   Compare
		want string
	}{{Less, "gap"}, {Any, "overlapping"}} {
		c.Rows[1].When = test.op
		if _, err := c.Table(); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatal(test, err)
		}
	}
	c.Rows[1].When = Different
	c.Rows[1].Update = SetValue
	if _, err := c.Table(); err == nil || !strings.Contains(err.Error(), "invariant") {
		t.Fatal(err)
	}
}

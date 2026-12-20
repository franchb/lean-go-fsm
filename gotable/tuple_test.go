package gotable

import (
	"bytes"
	"strings"
	"testing"
)

func TestTupleValidation(t *testing.T) {
	type datum = Tuple[string, uint8]
	type rule = TupleRule[string, string, string, uint8]
	type set = Assignment[uint8]
	chart := TupleChart[string, string, string, uint8]{
		Name: "Sensor", Fields: []string{"part", "attempt"}, Initial: datum{"read", []uint8{1, 2}},
		Configs: []datum{{"read", []uint8{1, 2}}, {"read", []uint8{2, 2}}},
		Inputs:  []datum{{"signal", []uint8{2, 1}}},
		Rows:    []rule{{Source: "read", Event: "signal", Target: "read", When: []Compare{Any, Less}, Set: []set{{Op: StorePayload}, {Op: SetValue, Value: 2}}}}}
	tab, err := chart.Table()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err = tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	decoded, err := Read(&b)
	if err != nil || decoded.Rows[0].Target != "readV2V2" {
		t.Fatal(err)
	}
	decoded.Tuples.Rows[0].Set[0].Op = Keep
	if _, err := decoded.Compile(); err == nil {
		t.Fatal("accepted changed assignment")
	}
	bad := func(rows []rule, message string) {
		t.Helper()
		c := chart
		c.Rows = rows
		if _, err := c.Table(); err == nil || !strings.Contains(err.Error(), message) {
			t.Fatalf("want %s, got %v", message, err)
		}
	}
	r := chart.Rows[0]
	bad([]rule{r, r}, "overlapping")
	bad(nil, "gap")
	r.Set = []set{{Op: StorePayload}, {Op: StorePayload}}
	bad([]rule{r}, "invariant")
	r.Set = r.Set[:1]
	bad([]rule{r}, "assignment count")
	r.Refuse = true
	bad([]rule{r}, "effects")
	r.When = []Compare{Any}
	bad([]rule{r}, "comparison count")
	chart.Fields[1] = "part"
	if _, err := chart.Table(); err == nil {
		t.Fatal("duplicate field")
	}
}

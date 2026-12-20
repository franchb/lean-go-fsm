package gotable

import (
	"bytes"
	"errors"
	"testing"
)

func TestFixtureReachability(t *testing.T) {
	tab := Table[string, string, string]{Name: "Pass", Initial: "same", States: []string{"same"}, Events: []string{"pay", "miss"}, Actions: []string{"ship"},
		Rows: []Row[string, string, string]{{"same", "pay", "same", nil}}, Properties: []Property{RequiresBefore("ship", "pay")}}
	for _, limit := range []int{0, -1, 1} {
		tab.FixtureLimit = limit
		var b bytes.Buffer
		if err := tab.WriteMonitorFixtures(&b); err == nil || b.Len() != 0 {
			t.Fatal(limit, err)
		}
	}
	tab.FixtureLimit = 2
	suite, err := tab.MonitorFixtures()
	if err != nil || len(suite.Cases) != 4 || len(suite.Memories) != 2 {
		t.Fatal(suite, err)
	}
	if !suite.Cases[3].Before.Flags[0] || suite.Cases[3].Expected.Handled || !suite.Cases[3].Before.Equal(suite.Cases[3].After) {
		t.Fatal(suite.Cases)
	}
	stop := errors.New("stop")
	if err := suite.Check(func([]string, string) (Memory, Observation, Memory, error) {
		return Memory{}, Observation{}, Memory{}, stop
	}); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	tab.Properties = nil
	tab.Progress = []ProgressRule{Within(0, "same")}
	if s, err := tab.MonitorFixtures(); err != nil || len(s.Cases) != 2 {
		t.Fatal(s, err)
	}
}

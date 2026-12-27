package parcel_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	m "example.org/flat-membership/machine"
)

func TestFlatMembership(t *testing.T) {
	want, err := os.ReadFile("membership.tsv")
	if err != nil {
		t.Fatal(err)
	}
	states := []m.State{m.StateDraft(), m.StateQueued(), m.StateSent(), m.StateCancelled()}
	nodes := []m.Node{m.NodeDraft(), m.NodeQueued(), m.NodeSent(), m.NodeCancelled()}
	var got strings.Builder
	for i, state := range states {
		for j, node := range nodes {
			member := m.InState(state, node)
			if member != (i == j) {
				t.Fatalf("flat membership %s/%s = %t", state, node, member)
			}
			fmt.Fprintf(&got, "%s\t%s\t%t\n", state, node, member)
		}
	}
	if got.String() != string(want) {
		t.Fatalf("Go membership:\n%sLean membership:\n%s", got.String(), want)
	}
}

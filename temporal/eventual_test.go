package temporal_test

import (
	"github.com/franchb/lean-go-fsm/temporal"
	"testing"
)

// Compare DFS against independent backward elimination on every directed
// three-vertex graph, every pending set, and each starting vertex.
func TestEventuallyFiniteGraphs(t *testing.T) {
	for mask := range 1 << 9 {
		next := func(i int) []temporal.Edge[int, int] {
			var edges []temporal.Edge[int, int]
			for j := range 3 {
				if mask&(1<<(3*i+j)) != 0 {
					edges = append(edges, temporal.Edge[int, int]{Event: j, To: j})
				}
			}
			return edges
		}
		for work := range 8 {
			pending := func(i int) bool { return work&(1<<i) != 0 }
			var passed [3]bool
			for range 3 {
				for i := range 3 {
					edges := next(i)
					all := len(edges) > 0
					for _, e := range edges {
						all = all && passed[e.To]
					}
					passed[i] = !pending(i) || all
				}
			}
			for root := range 3 {
				got := temporal.Eventually(root, next, pending, 0)
				if (got == nil) != passed[root] {
					t.Fatalf("graph %09b pending %03b root %d returned %v", mask, work, root, got)
				}
			}
		}
	}
}

package fsmtest

import "slices"

// BoundaryValues returns the extremes and the threshold and adjacent
// values of each comparison in sorted order. It never wraps an endpoint.
// For predicates over several independent fields, take the product of
// the lists for each field. Cross-field guards require additional cases.
func BoundaryValues[T ~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uint](thresholds ...T) []T {
	top := ^T(0)
	values := []T{0, top}
	for _, x := range thresholds {
		if x > 0 {
			values = append(values, x-1)
		}
		values = append(values, x)
		if x < top {
			values = append(values, x+1)
		}
	}
	slices.Sort(values)
	return slices.Compact(values)
}

// GuardStep is a byte-valued public trigger in a guard-fixtures trace.
type GuardStep struct {
	Source  string `json:"source"`
	Trigger string `json:"trigger"`
	Value   uint8  `json:"value"`
	Enabled bool   `json:"enabled"`
	Target  string `json:"target"`
}

// GuardSuite contains a shortest setup followed by each boundary probe.
type GuardSuite struct {
	Schema  string        `json:"schema"`
	Machine string        `json:"machine"`
	Initial string        `json:"initial"`
	Values  []int         `json:"values"`
	Cases   [][]GuardStep `json:"cases"`
}

package fsmtest

import (
	"math"
	"slices"
	"testing"
)

func TestBoundaryValues(t *testing.T) {
	if got := BoundaryValues[uint64](0, math.MaxUint64, math.MaxUint64, 1); !slices.Equal(got, []uint64{0, 1, 2, math.MaxUint64 - 1, math.MaxUint64}) {
		t.Fatal(got)
	}
	type score uint8
	thresholds := []score{32, 200, 32, 0, 255}
	points := BoundaryValues(thresholds...)
	for input := range 256 {
		if !slices.ContainsFunc(points, func(w score) bool {
			for _, c := range thresholds {
				if (score(input) < c) != (w < c) || (score(input) == c) != (w == c) {
					return false
				}
			}
			return true
		}) {
			t.Fatalf("no representative for %d", input)
		}
	}
}

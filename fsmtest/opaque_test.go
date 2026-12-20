package fsmtest

import (
	"cmp"
	"math"
	"testing"
)

func TestCompareID(t *testing.T) {
	type id [16]byte
	if got := CompareID(new(id{}), new(id{})); got != SameID {
		t.Fatalf("two zero IDs at different addresses: %q", got)
	}
	if got := CompareID(new(id{}), new(id{15: 1})); got != DifferentID {
		t.Fatalf("distinct IDs: %q", got)
	}
}

func TestCompareVersion(t *testing.T) {
	for _, tt := range []struct {
		left, right uint64
		want        Relation
	}{
		{0, math.MaxUint64, Older},
		{math.MaxUint64, 0, Newer},
		{0, 0, Equal},
	} {
		if got := CompareVersion(&tt.left, &tt.right, cmp.Compare[uint64]); got != tt.want {
			t.Fatalf("version %d against %d: got %q, want %q", tt.left, tt.right, got, tt.want)
		}
	}

	// The adapter supplies the order, even for non-comparable tokens.
	rank := map[string]int{"z": 1, "a": 10}
	compare := func(a, b []byte) int { return rank[string(a)] - rank[string(b)] }
	a, z := []byte("a"), []byte("z")
	if CompareVersion(&a, &z, compare) != Newer || CompareVersion(&z, &a, compare) != Older {
		t.Fatal("lost adapter order")
	}
}

func TestCompareAbsence(t *testing.T) {
	for _, tt := range []struct {
		left, right *int
		want        Relation
	}{
		{nil, new(0), LeftAbsent},
		{new(0), nil, RightAbsent},
		{nil, nil, BothAbsent},
	} {
		if got := CompareID(tt.left, tt.right); got != tt.want {
			t.Fatalf("ID: got %q, want %q", got, tt.want)
		}
		got := CompareVersion(tt.left, tt.right, func(a, b int) int {
			t.Fatal("ordered a missing version")
			return 0
		})
		if got != tt.want {
			t.Fatalf("version: got %q, want %q", got, tt.want)
		}
	}
}

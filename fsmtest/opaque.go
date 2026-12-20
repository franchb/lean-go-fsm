package fsmtest

// Relation is a symbolic observation of two values. Absence describes the
// operands, so two missing IDs cannot be mistaken for a matching pair.
type Relation string

const (
	LeftAbsent  Relation = "left-absent"
	RightAbsent Relation = "right-absent"
	BothAbsent  Relation = "both-absent"

	SameID      Relation = "same"
	DifferentID Relation = "different"

	Older Relation = "older"
	Equal Relation = "equal"
	Newer Relation = "newer"
)

func absence[T any](left, right *T) Relation {
	switch {
	case left == nil && right == nil:
		return BothAbsent
	case left == nil:
		return LeftAbsent
	case right == nil:
		return RightAbsent
	default:
		return ""
	}
}

// CompareID compares two optional IDs by value. Use nil for absence and
// supply immutable IDs whose Go equality means identity in the application.
func CompareID[T comparable](left, right *T) Relation {
	if missing := absence(left, right); missing != "" {
		return missing
	}
	if *left == *right {
		return SameID
	}
	return DifferentID
}

// CompareVersion orders left relative to right. For two present versions
// in the same ordering domain, compare must return a negative result for
// older, zero for equal and a positive result for newer. A nil operand is
// absent and bypasses compare. Use cmp.Compare[T] for natural order.
func CompareVersion[T any](left, right *T, compare func(T, T) int) Relation {
	if missing := absence(left, right); missing != "" {
		return missing
	}
	switch n := compare(*left, *right); {
	case n < 0:
		return Older
	case n > 0:
		return Newer
	default:
		return Equal
	}
}

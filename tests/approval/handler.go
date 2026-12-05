// Package approval is a Go service that routes submitted scores.
package approval

//go:generate lean-go-fsm gen model/source/Approval.lean -o machine

type Decision struct {
	Branch string
	State  string
	Output string
}

func Submit(score uint8) Decision {
	if score >= 70 {
		return Decision{"Approve", "Approved", "ReleaseFunds"}
	}
	return Decision{"Review", "InReview", "QueueReview"}
}

package link

import (
	"context"

	"github.com/qmuntal/stateless"
)

// DynamicLink is valid upstream Go. Its target is chosen by a function.
func DynamicLink() *stateless.StateMachine {
	sm := stateless.NewStateMachine("offline")
	sm.Configure("offline").PermitDynamic("connect", func(context.Context, ...any) (stateless.State, error) {
		return "open", nil
	})
	return sm
}

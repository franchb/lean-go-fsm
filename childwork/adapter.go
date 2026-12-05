package childwork

import (
	"context"
	"fmt"

	model "github.com/franchb/lean-go-fsm/childwork/machine"
)

// Worker starts and cancels asynchronous work by key. Start returns after the
// worker accepts the request. Results come back separately through Session.Report.
// A durable worker should handle repeated start or cancel requests for the same key.
type Worker interface {
	Start(context.Context, Key) error
	Cancel(context.Context, Key) error
}

// Adapter delivers a single committed effect to the worker or its parent.
type Adapter struct {
	Worker Worker
	Notify func(context.Context, Result) error
}

// Deliver routes an intent by its captured key. Deliver a transition's intents in order.
func (a Adapter) Deliver(ctx context.Context, e Intent) error {
	switch e.Action {
	case model.ActionStartChild().String():
		return a.Worker.Start(ctx, e.Key)
	case model.ActionCancelChild().String():
		return a.Worker.Cancel(ctx, e.Key)
	case model.ActionParentSucceeded().String(), model.ActionParentFailed().String():
		return a.Notify(ctx, Result{Key: e.Key, Success: e.Action == model.ActionParentSucceeded().String()})
	default:
		return fmt.Errorf("childwork: unknown effect %v", e.Action)
	}
}

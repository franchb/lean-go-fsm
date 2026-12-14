package service

import (
	"context"
	"errors"
	"time"

	w "github.com/franchb/lean-go-fsm/workflow"
)

// Processor uses a durable (run,key) idempotency key. False with no error
// denotes a definitive shipping rejection. Errors are uncertain outcomes.
type Processor interface {
	Execute(ctx context.Context, run, key, action string) (bool, error)
}

type Worker struct {
	Store     w.Store
	Processor Processor
	Lease     time.Duration
}

// Once processes at most one queued command and one external action.
// A crash after Execute can repeat it. Admit persists the result before Ack.
func (worker Worker) Once(ctx context.Context) (bool, error) {
	_, consumed, err := worker.Store.ConsumeAny(ctx, commands.StepOrBlock)
	if errors.Is(err, w.ErrBlocked) {
		// A durable block is progress. Continue delivering committed effects.
		consumed = true
	} else if err != nil {
		return false, err
	}
	c, ok, err := worker.Store.ClaimNext(ctx, worker.Lease)
	if !ok || err != nil {
		return consumed, err
	}
	id := key(c.Kind, c.Version, c.Index)
	if id != string(c.Payload) {
		return false, errors.New("invalid effect identity")
	}
	success, err := worker.Processor.Execute(ctx, c.Run, id, c.Kind)
	if err != nil {
		return false, err
	}
	outcome := "ok"
	if !success {
		if c.Kind != "ship" {
			return false, errors.New("unresolved external action")
		}
		outcome = "failed"
	}
	input, err := commands.Command(command{outcome, id})
	if err != nil {
		return false, err
	}
	if _, err := worker.Store.Admit(ctx, c.Run, "system-"+id, input); err != nil {
		return false, err
	}
	if _, err := worker.Store.Ack(ctx, c); err != nil {
		return false, err
	}
	return true, nil
}

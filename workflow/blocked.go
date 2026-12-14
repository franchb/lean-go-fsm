package workflow

import (
	"context"

	"github.com/franchb/lean-go-fsm/internal/commandblock"
)

// BlockedCommand identifies a pending FIFO head and its application reason code.
type BlockedCommand = commandblock.BlockedCommand

// ErrBlocked signals that ConsumeAny durably isolated a command. The next call
// can select a different run. The blocked command has no committed receipt.
var ErrBlocked = commandblock.ErrBlocked

// Block asks the store to isolate the current run until RetryBlocked. Return
// this from a Step only for a failure requiring intervention. Use a stable,
// nonempty reason code without private data. Ordinary errors remain retryable.
func Block(reason string) error { return commandblock.Block(reason) }

func (p postgres) ListBlocked(ctx context.Context) ([]BlockedCommand, error) {
	return commandblock.List(ctx, p.DB)
}

func (p postgres) RetryBlocked(ctx context.Context, run, id string) (bool, error) {
	return commandblock.Retry(ctx, p.DB, run, id)
}

func (s sqlite) ListBlocked(ctx context.Context) ([]BlockedCommand, error) {
	return commandblock.List(ctx, s.queue.DB())
}

func (s sqlite) RetryBlocked(ctx context.Context, run, id string) (bool, error) {
	return commandblock.Retry(ctx, s.queue.DB(), run, id)
}

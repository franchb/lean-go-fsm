package incomplete

import (
	"context"

	m "example.org/executor/machine"
)

type handlers struct{}

func (handlers) SuspendAccess(context.Context) error      { return nil }
func (handlers) RemoveShares(context.Context) error       { return nil }
func (handlers) RecordCancellation(context.Context) error { return nil }

// The consumer forgot RecordConfirmation.
var _ m.LocalHandlers = handlers{}

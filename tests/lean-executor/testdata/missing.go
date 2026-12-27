// This consumer forgot to implement BeginRevocation.
package missing

import (
	"context"

	"example.org/lean-executor/machine"
)

type handlers struct{}

func (handlers) Invalidate(context.Context) error { return nil }
func (handlers) Unshare(context.Context) error    { return nil }

var _ revocation.LocalHandlers = handlers{}

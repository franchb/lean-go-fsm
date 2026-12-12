package sqliteoutbox

import (
	"context"
	"errors"
	"time"
)

// Lease keeps ownership separate from the stable delivery identity.
type Lease[T any] struct {
	Delivery[T]
	claim *deliveryClaim[T]
}

// LeaseNext acquires one available head without running a callback. The
// caller must either acknowledge it or allow the lease to expire.
func (s *Queue[T]) LeaseNext(ctx context.Context, duration time.Duration) (Lease[T], bool, error) {
	if duration < time.Microsecond {
		return Lease[T]{}, false, errors.New("lease must be at least one microsecond")
	}
	local := *s
	local.options.DeliveryLease = duration
	c, err := local.claimNext(ctx, nil)
	if c == nil {
		return Lease[T]{}, false, err
	}
	return Lease[T]{c.delivery, c}, true, nil
}

// Acknowledge checks the original identity and the current unexpired token.
func (s *Queue[T]) Acknowledge(ctx context.Context, l Lease[T]) error {
	if l.claim == nil || l.claim.store.db != s.db || l.ID != l.claim.delivery.ID {
		return ErrStaleClaim
	}
	return s.finishDelivery(ctx, l.claim, true)
}

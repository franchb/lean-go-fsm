package sqliteoutbox

import (
	"context"
	"database/sql"
)

type deliveryClaimKey struct{}

func (c *deliveryClaim[T]) callHandler(ctx context.Context, handle func(context.Context, Delivery[T]) error) error {
	defer c.handlerDone.Store(true)
	return handle(context.WithValue(ctx, deliveryClaimKey{}, c.renew), c.delivery)
}

// Renew extends the current delivery attempt through at least one DeliveryLease
// interval from now. Pass the context supplied to a DeliverNext or DeliverAny
// handler, or a context derived from it. An absent, expired, or replaced claim
// or a context kept after the handler returns yields ErrStaleClaim.
func Renew(ctx context.Context) error {
	renew, ok := ctx.Value(deliveryClaimKey{}).(func(context.Context) error)
	if !ok {
		return ErrStaleClaim
	}
	return renew(ctx)
}

func (claim *deliveryClaim[T]) renew(ctx context.Context) error {
	if claim.handlerDone.Load() {
		return ErrStaleClaim
	}
	s := claim.store
	return s.Transaction(ctx, func(tx *sql.Tx) error {
		// The handler may have returned while this call waited for the write lock.
		if claim.handlerDone.Load() {
			return ErrStaleClaim
		}
		now := s.options.Now()
		until := now.Add(s.options.DeliveryLease)
		// Keep the later (seconds, nanoseconds) pair if the clock moved back.
		return claim.execCurrent(ctx, tx, now, `UPDATE delivery_claims
			SET expires_sec = max(expires_sec, ?1),
			    expires_nsec = CASE WHEN (expires_sec, expires_nsec) < (?1, ?2)
			                        THEN ?2 ELSE expires_nsec END`,
			until.Unix(), until.Nanosecond())
	})
}

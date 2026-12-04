package durable

import (
	"context"
	"encoding/json"
	"time"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// ActionID is stable across retries, including after process restart.
type ActionID struct {
	UploadID string
	Version  int64
	Index    int
}

type Delivery struct {
	ID   ActionID
	Kind string
	Data machine.Data
}

var (
	ErrDeliveryInFlight = sqliteoutbox.ErrDeliveryInFlight
	ErrStaleClaim       = sqliteoutbox.ErrStaleClaim
	ErrDeliveryParked   = sqliteoutbox.ErrDeliveryParked
	ErrStalePark        = sqliteoutbox.ErrStalePark
)

type DeliveryDeferredError = sqliteoutbox.DeliveryDeferredError

// RetryAfter requests a durable delay before retrying the current action.
func RetryAfter(delay time.Duration) error { return sqliteoutbox.RetryAfter(delay) }

// Park holds the current action for operator repair.
func Park(reason string) error { return sqliteoutbox.Park(reason) }

// Renew extends the active attempt using its handler context.
func Renew(ctx context.Context) error { return sqliteoutbox.Renew(ctx) }

func uploadID(id sqliteoutbox.ActionID) ActionID {
	return ActionID{id.InstanceID, id.Version, id.Index}
}

func uploadHandler(handle func(context.Context, Delivery) error) func(context.Context, sqliteoutbox.Delivery[machine.Data]) error {
	return func(ctx context.Context, d sqliteoutbox.Delivery[machine.Data]) error {
		return handle(ctx, Delivery{uploadID(d.ID), d.Kind, d.Data})
	}
}

// DeliverNext leases and delivers the oldest pending effect for one upload.
func (s *Store) DeliverNext(ctx context.Context, id string, handle func(context.Context, Delivery) error) (bool, error) {
	return s.queue.DeliverNext(ctx, id, uploadHandler(handle))
}

// DeliverAny discovers an available head across uploads.
func (s *Store) DeliverAny(ctx context.Context, handle func(context.Context, Delivery) error) (bool, error) {
	return s.queue.DeliverAny(ctx, uploadHandler(handle))
}

type ParkedDelivery struct {
	ID      ActionID
	Kind    string
	Payload json.RawMessage
	Reason  string
	ParkID  string
}

// ListParked inspects stored effects without claiming them.
func (s *Store) ListParked(ctx context.Context) ([]ParkedDelivery, error) {
	rows, err := s.queue.ListParked(ctx)
	if err != nil {
		return nil, err
	}
	var parked []ParkedDelivery
	for _, p := range rows {
		parked = append(parked, ParkedDelivery{uploadID(p.ID), p.Kind, p.Payload, p.Reason, p.ParkID})
	}
	return parked, nil
}

// Requeue releases exactly the previously inspected parking occurrence.
func (s *Store) Requeue(ctx context.Context, id ActionID, parkID string) error {
	return s.queue.Requeue(ctx, sqliteoutbox.ActionID{InstanceID: id.UploadID, Version: id.Version, Index: id.Index}, parkID)
}

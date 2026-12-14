package workflow

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"

	pg "github.com/franchb/lean-go-fsm/pgworkflow"
	q "github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// Revision identifies the observed run, command version and exact snapshot
// digest. A live migration can change bytes without advancing the version.
// This value is a concurrency precondition, never an authorization token.
type Revision struct {
	Run     string
	Version int64
	Digest  [sha256.Size]byte
}

var ErrStaleRevision = errors.New("stale workflow revision")

// LoadRevision returns a precondition and the snapshot from the same read.
func LoadRevision(ctx context.Context, s Store, run string) (Revision, []byte, error) {
	v, raw, err := s.Load(ctx, run)
	if err != nil {
		return Revision{}, nil, err
	}
	return Revision{Run: run, Version: v, Digest: sha256.Sum256(raw)}, raw, nil
}

// DispatchAt immediately checks and commits a new command only at the
// supplied revision. A matching retry returns the original pending or
// committed receipt first. Other queued work returns ErrBusy. A stale
// revision or step error leaves no new admission, decision or effects.
func DispatchAt(ctx context.Context, s Store, run, id, input string, expected Revision, step Step) (Receipt, error) {
	if step == nil {
		return Receipt{}, errors.New("missing workflow handler")
	}
	checked := func(v int64, raw []byte, wire string) (Decision, error) {
		if expected.Run != run || expected.Version != v || expected.Digest != sha256.Sum256(raw) {
			return Decision{}, ErrStaleRevision
		}
		return step(raw, wire)
	}
	switch db := s.(type) {
	case postgres:
		return pg.DispatchOnce(ctx, db.DB, run, id, input, checked)
	case sqlite:
		a, err := db.queue.DispatchOnce(ctx, run, id, input, func(tx *sql.Tx, a q.Admission) (q.CommandDecision, error) {
			return db.apply(ctx, tx, a, checked)
		})
		if errors.Is(err, q.ErrCommandReuse) {
			return Receipt{}, ErrReuse
		}
		if busy(err) || errors.Is(err, q.ErrCommandPending) {
			return Receipt{}, ErrBusy
		}
		return receipt(a), err
	default:
		return Receipt{}, errors.New("conditional dispatch requires a built-in workflow store")
	}
}

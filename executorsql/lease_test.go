package executorsql_test

import (
	"database/sql"
	"errors"
	"math"
	"testing"
	"time"

	es "github.com/franchb/lean-go-fsm/executorsql"
)

func clockedStartup(t *testing.T, now *int64, actions ...string) *es.Store {
	t.Helper()
	db, _ := sqliteStore(t)
	ctx := t.Context()
	s, err := es.OpenWithClock(ctx, db, func() time.Time { return time.Unix(0, *now) })
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateOrRestore(ctx, "w", func(*sql.Tx) (es.Startup, error) {
		return es.Startup{State: "ready", Plan: es.Plan{Workflow: "w", Operation: es.StartupOperation, Actions: actions}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLeaseBoundsAndStartup(t *testing.T) {
	ctx := t.Context()
	now := int64(1)
	s := clockedStartup(t, &now, "send", "send")
	if _, err := s.ClaimNext(ctx, "w", 0); err == nil {
		t.Fatal("zero TTL")
	}
	if _, err := s.ClaimNext(ctx, "w", math.MaxInt64); err == nil {
		t.Fatal("overflow")
	}
	c, err := s.ClaimNext(ctx, "w", 5)
	if err != nil || c.Revision != 0 || c.ExpiresAt().UnixNano() != 6 {
		t.Fatal(c, err)
	}
	if err = s.Ack(ctx, c.Key()); !errors.Is(err, es.ErrLeaseRequired) {
		t.Fatal(err)
	}
	if err = s.DeliverNext(ctx, "w", func(es.Pending) error { t.Fatal("unfenced call"); return nil }); !errors.Is(err, es.ErrLeaseRequired) {
		t.Fatal(err)
	}
	now = 5
	if _, err = s.ClaimNext(ctx, "w", 5); !errors.Is(err, es.ErrLeased) {
		t.Fatal(err)
	}
	now = 6
	if err = s.AckClaim(ctx, c); !errors.Is(err, es.ErrStaleClaim) {
		t.Fatal(err)
	}
	replacement, err := s.ClaimNext(ctx, "w", 5)
	if err != nil || replacement.Key() != c.Key() {
		t.Fatal(replacement, err)
	}
	if err = s.AckClaim(ctx, c); !errors.Is(err, es.ErrStaleClaim) {
		t.Fatal(err)
	}
	if err = s.AckClaim(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	changed, err := s.ClaimNext(ctx, "w", 10)
	if err != nil || changed.Key().Ordinal != 1 {
		t.Fatal(changed, err)
	}
	if err = s.AckClaim(ctx, replacement); !errors.Is(err, es.ErrStaleClaim) {
		t.Fatal(err)
	}
	if err = s.AckClaim(ctx, changed); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimNext(ctx, "w", 5); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

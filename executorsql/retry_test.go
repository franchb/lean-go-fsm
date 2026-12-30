package executorsql_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	es "github.com/franchb/lean-go-fsm/executorsql"
)

func TestLostLastAttemptParksBeforeTakeover(t *testing.T) {
	ctx := t.Context()
	now := int64(1)
	s := clockedStartup(t, &now, "open", "watch")
	policy := es.RetryPolicy{MaxAttempts: 1, InitialDelay: time.Second, MaxDelay: time.Second}
	broken := policy
	broken.MaxDelay = time.Nanosecond
	if _, err := s.ClaimNextWithPolicy(ctx, "w", 1, broken); err == nil {
		t.Fatal("invalid policy accepted")
	}
	first, err := s.ClaimNextWithPolicy(ctx, "w", 1, policy)
	if err != nil {
		t.Fatal(err)
	}
	now++
	if _, err = s.ClaimNext(ctx, "w", 1); !errors.Is(err, es.ErrParked) {
		t.Fatal(err)
	}
	if err = s.Retry(ctx, first, "late"); !errors.Is(err, es.ErrStaleClaim) {
		t.Fatal(err)
	}
	parked, err := s.ListParked(ctx)
	if err != nil || len(parked) != 1 || parked[0].Key != first.Key() || parked[0].Attempts != 1 {
		t.Fatal(parked, err)
	}
	if err = s.Requeue(ctx, parked[0]); err != nil {
		t.Fatal(err)
	}
	live, err := s.ClaimNext(ctx, "w", 1)
	if err != nil || live.Key() != first.Key() {
		t.Fatal(live, err)
	}
	if err = s.AckClaim(ctx, live); err != nil {
		t.Fatal(err)
	}
	if err = s.Requeue(ctx, parked[0]); !errors.Is(err, es.ErrStalePark) {
		t.Fatal(err)
	}
	second, err := s.ClaimNext(ctx, "w", 1)
	if err != nil || second.Key().Ordinal != 1 {
		t.Fatal(second, err)
	}
	if err = s.Retry(ctx, second, "not configured"); err == nil {
		t.Fatal("applied old policy to new key")
	}
	if err = s.Park(ctx, second, "review"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.ClaimReady(ctx, []string{"w"}, 1, policy); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

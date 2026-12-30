package executor_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	m "example.org/executor/machine"
	es "github.com/franchb/lean-go-fsm/executorsql"
)

type retryProvider struct{ failure error }

func (p retryProvider) NotifyProvider(context.Context) error { return p.failure }
func (retryProvider) NotifyOwner(context.Context) error      { return errors.New("unexpected owner call") }

// Run the generated delivery method and check the key actually offered to
// the provider. A failed attempt leaves advancement to a later worker.
func sendRetry(t *testing.T, c es.Claim, want es.Key, failure error) {
	t.Helper()
	var offered es.Key
	_, err := m.EffectPlan(c.Plan).DeliverNext(t.Context(), func(k m.DeliveryKey) m.ExternalHandlers {
		offered = es.Key(k)
		return retryProvider{failure}
	})
	if !errors.Is(err, failure) || offered != want || c.Key() != want || string(c.Payload) != "alice" {
		t.Fatalf("claim %v offered %v, want %v, payload %q: %v", c.Key(), offered, want, c.Payload, err)
	}
}

func seedRetries(t *testing.T, s *es.Store, workflow string, ids ...string) {
	t.Helper()
	ctx := t.Context()
	if err := s.Create(ctx, workflow, m.StateCancelling().String()); err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		q := journalCommand(id, m.EventRetry())
		q.Workflow = workflow
		if out, err := runJournal(ctx, s, q); err != nil || out.Replay || out.Receipt == nil {
			t.Fatal(workflow, id, out, err)
		}
	}
}

func TestJournalRetries(t *testing.T) { databases(t, testJournalRetries) }

func testJournalRetries(t *testing.T, dsn string) {
	ctx := t.Context()
	now := time.Unix(100, 0)
	open := func() (*sql.DB, *es.Store) {
		t.Helper()
		db, _ := journalDB(t, dsn)
		s, err := es.OpenWithClock(ctx, db, func() time.Time { return now })
		if err != nil {
			t.Fatal(err)
		}
		return db, s
	}
	db, s := open()
	const failed, healthy, busy = "retry-failed", "retry-healthy", "retry-busy"
	seedRetries(t, s, failed, "first", "second")
	seedRetries(t, s, healthy, "first", "second")
	seedRetries(t, s, busy, "first")

	const ttl = time.Minute
	policy := es.RetryPolicy{MaxAttempts: 4, InitialDelay: 2 * time.Second, MaxDelay: 5 * time.Second}
	first := es.Key{Workflow: failed, Operation: "first"}
	expectBlocked := func(reason error) {
		t.Helper()
		if _, err := s.ClaimNext(ctx, failed, ttl); !errors.Is(err, reason) {
			t.Fatalf("claim at %v: got %v, want %v", now, err, reason)
		}
		if p, err := s.Head(ctx, failed); err != nil || p.Key() != first {
			t.Fatal("blocked head changed", p, err)
		}
	}
	drainHealthy := func(id string) {
		t.Helper()
		c, err := s.ClaimReady(ctx, []string{failed, busy, healthy}, ttl, policy)
		if err != nil {
			t.Fatal(err)
		}
		sendRetry(t, c, es.Key{Workflow: healthy, Operation: id}, nil)
		if err := s.AckClaim(ctx, c); err != nil {
			t.Fatal(err)
		}
	}

	held, err := s.ClaimNextWithPolicy(ctx, busy, ttl, policy)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.ClaimNextWithPolicy(ctx, failed, ttl, policy)
	if err != nil {
		t.Fatal(err)
	}
	unavailable := errors.New("provider unavailable")
	for i, delay := range []time.Duration{2 * time.Second, 4 * time.Second, 5 * time.Second, 0} {
		sendRetry(t, c, first, unavailable)
		if err := s.Retry(ctx, c, unavailable.Error()); err != nil {
			t.Fatal(err)
		}
		if err := s.AckClaim(ctx, c); !errors.Is(err, es.ErrStaleClaim) {
			t.Fatalf("failed claim could advance: %v", err)
		}
		// Lose every in-memory copy of the retry schedule, including the
		// policy after the first failure and the final parking decision.
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		db, s = open()
		if delay == 0 {
			break
		}
		if i == 0 {
			drainHealthy("first") // Skip a delayed head and a live lease.
			sendRetry(t, held, es.Key{Workflow: busy, Operation: "first"}, nil)
			if err := s.AckClaim(ctx, held); err != nil {
				t.Fatal(err)
			}
		}
		now = now.Add(delay - time.Nanosecond)
		expectBlocked(es.ErrDeferred)
		now = now.Add(time.Nanosecond)
		// The plain API must honor the saved policy at every retry.
		c, err = s.ClaimNext(ctx, failed, ttl)
		if err != nil {
			t.Fatalf("claim at retry deadline %v: %v", now, err)
		}
	}

	now = now.Add(time.Hour)
	expectBlocked(es.ErrParked)
	drainHealthy("second") // Skip a parked head and an empty workflow.
	if _, err := s.Head(ctx, healthy); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("healthy workflow did not drain", err)
	}
	parked := retryParking(t, s, first, unavailable.Error())
	if parked.Attempts != policy.MaxAttempts {
		t.Fatal(parked)
	}
	_, other := open()
	checkRetryRecovery(t, s, other, parked)
}

func checkRetryRecovery(t *testing.T, s, other *es.Store, parked es.Parked) {
	t.Helper()
	ctx := t.Context()
	const ttl = time.Minute
	first := parked.Key
	failed := first.Workflow
	raceRequeue(t, s, other, parked)

	// A second parking of the same key must fence the old operator token.
	c, err := s.ClaimNext(ctx, failed, ttl)
	if err != nil || c.Key() != first {
		t.Fatal(c, err)
	}
	if err := s.Park(ctx, c, "operator hold"); err != nil {
		t.Fatal(err)
	}
	again := retryParking(t, other, first, "operator hold")
	if again.ParkID == parked.ParkID {
		t.Fatal("reused parking identity", again)
	}
	if err := other.Requeue(ctx, parked); !errors.Is(err, es.ErrStalePark) {
		t.Fatal("old token released a new hold", err)
	}
	if _, err := s.ClaimNext(ctx, failed, ttl); !errors.Is(err, es.ErrParked) {
		t.Fatal("manual hold did not block the suffix", err)
	}
	if err := s.Requeue(ctx, again); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second"} {
		c, err = other.ClaimNext(ctx, failed, ttl)
		if err != nil {
			t.Fatal(err)
		}
		sendRetry(t, c, es.Key{Workflow: failed, Operation: id}, nil)
		if err := other.AckClaim(ctx, c); err != nil {
			t.Fatal(err)
		}
		if err := s.Requeue(ctx, again); !errors.Is(err, es.ErrStalePark) {
			t.Fatal("completed key revived", err)
		}
	}
	if _, err := s.Head(ctx, failed); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unexpected pending work", err)
	}
	items, err := s.ListParked(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range items {
		if p.Key.Workflow == failed {
			t.Fatal("completed work still listed as parked", p)
		}
	}
}

func retryParking(t *testing.T, s *es.Store, key es.Key, reason string) es.Parked {
	t.Helper()
	items, err := s.ListParked(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range items {
		if p.Key == key && p.Reason == reason {
			return p
		}
	}
	t.Fatalf("missing parking of %v for %q in %v", key, reason, items)
	return es.Parked{}
}

func raceRequeue(t *testing.T, a, b *es.Store, p es.Parked) {
	t.Helper()
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, operator := range []*es.Store{a, b} {
		go func() {
			<-start
			results <- operator.Requeue(t.Context(), p)
		}()
	}
	close(start)
	x, y := <-results, <-results
	if x != nil {
		x, y = y, x
	}
	if x != nil || !errors.Is(y, es.ErrStalePark) {
		t.Fatalf("want one release and one stale token, got %v and %v", x, y)
	}
}

package executor_test

import (
	"database/sql"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	m "example.org/executor/machine"
	es "github.com/franchb/lean-go-fsm/executorsql"
)

func TestLeasedWorkers(t *testing.T) { databases(t, testLeasedWorkers) }

func testLeasedWorkers(t *testing.T, dsn string) {
	ctx := t.Context()
	db, a := journalDB(t, dsn)
	// Use Retry from an already initialized cancelling workflow. This row
	// contains an external call and requires no local handler.
	if err := a.Create(ctx, "leased", m.StateCancelling().String()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second"} {
		q := journalCommand(id, m.EventRetry())
		q.Workflow = "leased"
		if _, err := runJournal(ctx, a, q); err != nil {
			t.Fatal(err)
		}
	}
	var tick atomic.Int64
	tick.Store(100)
	clock := func() time.Time { return time.Unix(tick.Load(), 0) }
	first, err := es.OpenWithClock(ctx, db, clock)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := journalDB(t, dsn)
	second, err := es.OpenWithClock(ctx, other, clock)
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan es.Claim, 1)
	release := make(chan struct{})
	late := make(chan error, 1)
	go func() {
		c, err := first.ClaimNext(ctx, "leased", time.Second)
		if err != nil {
			late <- err
			return
		}
		entered <- c
		select {
		case <-release:
			late <- first.AckClaim(ctx, c)
		case <-ctx.Done():
			late <- ctx.Err()
		}
	}()
	var original es.Claim
	select {
	case original = <-entered:
	case err := <-late:
		t.Fatal(err)
	}
	if _, err := second.ClaimNext(ctx, "leased", time.Second); !errors.Is(err, es.ErrLeased) {
		t.Fatal(err)
	}
	tick.Store(101)
	replacement, err := second.ClaimNext(ctx, "leased", time.Second)
	if err != nil || replacement.Key() != original.Key() || replacement.Key().Operation != "first" {
		t.Fatal(replacement, err)
	}
	close(release)
	if err := <-late; !errors.Is(err, es.ErrStaleClaim) {
		t.Fatal(err)
	}
	if err := second.AckClaim(ctx, replacement); err != nil {
		t.Fatal(err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	// An expired claim can be replaced after reopening the database.
	c, err := first.ClaimNext(ctx, "leased", time.Second)
	if err != nil || c.Key().Operation != "second" {
		t.Fatal(c, err)
	}
	reopened, _ := journalDB(t, dsn)
	recovered, err := es.OpenWithClock(ctx, reopened, clock)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = recovered.ClaimNext(ctx, "leased", time.Second); !errors.Is(err, es.ErrLeased) {
		t.Fatal(err)
	}
	tick.Store(102)
	retry, err := recovered.ClaimNext(ctx, "leased", time.Second)
	if err != nil || retry.Key() != c.Key() {
		t.Fatal(retry, err)
	}
	if err = recovered.AckClaim(ctx, retry); err != nil {
		t.Fatal(err)
	}
	if _, err = recovered.Head(ctx, "leased"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}

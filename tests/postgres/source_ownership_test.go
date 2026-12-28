package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"path/filepath"
	"testing"

	"github.com/franchb/lean-go-fsm/checkpoint"
	"github.com/franchb/lean-go-fsm/checkpoint/sqlstore"
	_ "github.com/mattn/go-sqlite3"
)

// Drop a successful auto-commit response without closing the database.
type lostWrite struct{ *sql.DB }

func (db lostWrite) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	if _, err := db.DB.ExecContext(ctx, q, args...); err != nil {
		return nil, err
	}
	return nil, errors.New("response lost")
}

func TestSourceOwnership(t *testing.T) {
	t.Run("PostgreSQL", func(t *testing.T) { testTakeover(t, open(t), open(t)) })
	t.Run("SQLite", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "source.db") + "?_busy_timeout=5000"
		connect := func() *sql.DB {
			db, err := sql.Open("sqlite3", path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			return db
		}
		testTakeover(t, connect(), connect())
	})
}

func testTakeover(t *testing.T, a, b *sql.DB) {
	ctx := t.Context()
	if err := sqlstore.Init(ctx, a); err != nil {
		t.Fatal(err)
	}
	rows := []checkpoint.Occurrence{{Position: 10, ID: 7}, {Position: math.MaxUint64, ID: 8}}
	claim := func(db sqlstore.DB, saved uint64) *sqlstore.Session {
		s, err := sqlstore.Claim(ctx, db, "in", math.MaxUint64, 5)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := s.Saved(); !ok || got != saved {
			t.Fatal(got, ok, saved)
		}
		if got := s.Batch(rows); got != nil {
			t.Fatal(got)
		}
		return s
	}
	reserve := func(s *sqlstore.Session, attempt uint64) checkpoint.Ticket {
		ticket, fresh, err := s.Submit(ctx, rows[0].Position)
		if err != nil || !fresh || ticket.Attempt != attempt {
			t.Fatal(ticket, fresh, err)
		}
		return ticket
	}
	first := claim(a, 5)
	old := reserve(first, 1)
	if !first.Receive(old, checkpoint.Confirmed) {
		t.Fatal("missing receipt")
	}

	// Delay the save until the replacement owns exactly the same cursor.
	run := make(chan struct{})
	outcome := make(chan error, 1)
	go func() { <-run; outcome <- first.Save(ctx, checkpoint.ReadyPrefix) }()
	second := claim(b, 5)
	close(run)
	if err := <-outcome; !errors.Is(err, sqlstore.ErrFenced) {
		t.Fatal(err)
	}
	newer := reserve(second, 2)
	if second.Receive(old, checkpoint.Confirmed) {
		t.Fatal("stale attempt confirmed")
	}
	if !second.Receive(newer, checkpoint.Confirmed) {
		t.Fatal(newer)
	}
	third := claim(lostWrite{a}, 5)
	if _, fresh, err := second.Submit(ctx, rows[1].Position); fresh || !errors.Is(err, sqlstore.ErrFenced) {
		t.Fatal(fresh, err)
	}
	// The response to reservation 3 is lost. Never expose its ticket or
	// reissue that number in the replacement session.
	if ticket, fresh, err := third.Submit(ctx, 10); fresh || ticket.Attempt != 0 || !errors.Is(err, checkpoint.ErrUnknown) {
		t.Fatal(ticket, fresh, err)
	}
	fourth := claim(b, 5)
	ticket := reserve(fourth, 4)
	op, err := ticket.Operation("in")
	if err != nil {
		t.Fatal(err)
	}
	q := checkpoint.Command{Stream: "in", Workflow: "w", Event: "accept"}
	if err = fourth.ConfirmCommand(ticket, q, func(string, string) (checkpoint.CommandRecord, error) {
		return checkpoint.CommandRecord{Workflow: "w", Operation: op, Event: "accept", Committed: true}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = fourth.Save(ctx, checkpoint.ReadyPrefix); err != nil {
		t.Fatal(err)
	}
	rows = rows[1:]
	testUncertainSave(t, a, b, claim, reserve)
}

func testUncertainSave(t *testing.T, a, b *sql.DB, claim func(sqlstore.DB, uint64) *sqlstore.Session, reserve func(*sqlstore.Session, uint64) checkpoint.Ticket) {
	ctx := t.Context()
	drop := &dropSave{DB: a}
	fifth := claim(drop, 10)
	last := reserve(fifth, 5)
	if !fifth.Receive(last, checkpoint.Confirmed) {
		t.Fatal(last)
	}
	drop.lose = true
	if err := fifth.Save(ctx, checkpoint.WholeBatch); !errors.Is(err, checkpoint.ErrUnknown) {
		t.Fatal(err)
	}
	if _, ok := fifth.Saved(); ok {
		t.Fatal("trusted uncertain save")
	}
	if err := fifth.Batch(nil); !errors.Is(err, checkpoint.ErrUnknown) {
		t.Fatal(err)
	}
	final, err := sqlstore.Claim(ctx, b, "in", math.MaxUint64, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := final.Saved(); !ok || got != math.MaxUint64 {
		t.Fatal(got, ok)
	}
}

type dropSave struct {
	*sql.DB
	lose bool
}

func (db dropSave) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	if db.lose {
		return lostWrite{db.DB}.ExecContext(ctx, q, args...)
	}
	return db.DB.ExecContext(ctx, q, args...)
}

// Package sqlstore adds durable ticket allocation and fenced checkpoint
// writes to a serialized source reader. It supports SQLite and PostgreSQL.
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"unicode/utf8"

	"github.com/franchb/lean-go-fsm/checkpoint"
)

// DB must execute each statement as its own committed transaction on the
// authoritative database. Use *sql.DB, never an open transaction or a replica.
type DB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// ErrFenced means this session must no longer be used. A new Claim fences
// the previous owner even if neither has advanced the cursor.
var ErrFenced = errors.New("checkpoint: reader no longer owns the cursor")

// Init creates the reader table. Never delete an active generation or
// reset its counters. Decimal strings preserve the entire uint64 range.
func Init(ctx context.Context, db DB) error {
	_, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS fsm_source_cursors (
      stream TEXT NOT NULL, generation TEXT NOT NULL,
      epoch BIGINT NOT NULL CHECK(epoch > 0), position_text TEXT NOT NULL, attempt TEXT NOT NULL,
      PRIMARY KEY(stream,generation))`)
	return err
}

// Session belongs to a single worker. Serialize calls and do not copy it.
// Fencing protects the cursor. It cannot revoke calls already sent to a sink.
type Session struct {
	db                 DB
	stream, generation string
	epoch              int64
	attempt            uint64
	reader             *checkpoint.Reader
	stopped            error
}

func decimal(n uint64) string { return strconv.FormatUint(n, 10) }

// Claim explicitly transfers ownership. The same statement reads the
// settled cursor and attempt high-water mark. Initial is used only for a new
// stream generation. After an ambiguous result, claim again before working.
func Claim(ctx context.Context, db DB, stream string, generation, initial uint64) (*Session, error) {
	if stream == "" || !utf8.ValidString(stream) {
		return nil, fmt.Errorf("checkpoint: invalid stream")
	}
	s := &Session{db: db, stream: stream, generation: decimal(generation)}
	var saved uint64
	err := db.QueryRowContext(ctx, `INSERT INTO fsm_source_cursors(stream,generation,epoch,position_text,attempt)
        VALUES($1,$2,1,$3,'0') ON CONFLICT(stream,generation) DO UPDATE
        SET epoch=fsm_source_cursors.epoch+1 WHERE fsm_source_cursors.epoch < 9223372036854775807
        RETURNING epoch, position_text,attempt`, stream, s.generation, decimal(initial)).Scan(&s.epoch, &saved, &s.attempt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("checkpoint: ownership counter exhausted")
	}
	if err != nil {
		return nil, err
	}
	s.reader = checkpoint.New(generation, saved, s.attempt)
	return s, nil
}

// Saved is the last cursor confirmed in this session, not a test of ownership.
func (s *Session) Saved() (uint64, bool) {
	if s.stopped != nil {
		return 0, false
	}
	return s.reader.Saved()
}

func (s *Session) Batch(rows []checkpoint.Occurrence) error {
	if s.stopped != nil {
		return s.stopped
	}
	return s.reader.Batch(rows)
}

func (s *Session) Receive(t checkpoint.Ticket, result checkpoint.Receipt) bool {
	return s.stopped == nil && s.reader.Receive(t, result)
}

func (s *Session) ConfirmCommand(t checkpoint.Ticket, q checkpoint.Command, lookup func(string, string) (checkpoint.CommandRecord, error)) error {
	if s.stopped != nil {
		return s.stopped
	}
	if q.Stream != s.stream {
		return checkpoint.ErrCommandMismatch
	}
	return s.reader.ConfirmCommand(t, q, lookup)
}

func (s *Session) Proposal(p checkpoint.Policy) (uint64, bool) {
	if s.stopped != nil {
		return 0, false
	}
	return s.reader.Proposal(p)
}

// Each update compares both counters as well as the ownership token. If a
// reply is lost, a later Claim orders the write wholly before or after the
// takeover. A write arriving after takeover cannot pass the predicate.
func (s *Session) update(ctx context.Context, saved, position, attempt uint64) error {
	result, err := s.db.ExecContext(ctx, `UPDATE fsm_source_cursors SET position_text=$1,attempt=$2
       WHERE stream=$3 AND generation=$4 AND epoch=$5 AND position_text=$6 AND attempt=$7`,
		decimal(position), decimal(attempt), s.stream, s.generation, s.epoch, decimal(saved), decimal(s.attempt))
	if err != nil {
		return errors.Join(checkpoint.ErrUnknown, err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return errors.Join(checkpoint.ErrUnknown, err)
	}
	if count != 1 {
		return ErrFenced
	}
	return nil
}

// Submit durably reserves the attempt before exposing a fresh ticket.
// On error no ticket is issued. An uncertain reservation may leave a gap.
func (s *Session) Submit(ctx context.Context, pos uint64) (checkpoint.Ticket, bool, error) {
	if s.stopped != nil {
		return checkpoint.Ticket{}, false, s.stopped
	}
	t, fresh, err := s.reader.Submit(pos)
	if err != nil || !fresh {
		return t, fresh, err
	}
	saved, _ := s.reader.Saved()
	if err := s.update(ctx, saved, saved, t.Attempt); err != nil {
		s.stopped = err
		return checkpoint.Ticket{}, false, err
	}
	s.attempt = t.Attempt
	return t, true, nil
}

// Save advances only the confirmed prefix. On ErrUnknown or ErrFenced,
// discard this session. A new owner must call Claim before processing.
func (s *Session) Save(ctx context.Context, policy checkpoint.Policy) error {
	if s.stopped != nil {
		return s.stopped
	}
	saved, _ := s.reader.Saved()
	err := s.reader.Save(policy, func(pos uint64) checkpoint.SaveResult {
		if e := s.update(ctx, saved, pos, s.attempt); e != nil {
			s.stopped = e
			return checkpoint.SaveUnknown
		}
		return checkpoint.SaveConfirmed
	})
	if s.stopped != nil {
		return s.stopped
	}
	return err
}

// ConfirmOutcome checks terminal evidence only on this session's stream.
func (s *Session) ConfirmOutcome(t checkpoint.Ticket, q checkpoint.Command, lookup checkpoint.OutcomeLookup) error {
	return s.ConfirmCommand(t, q, lookup.Verified)
}

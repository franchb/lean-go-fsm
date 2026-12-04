// Package durable persists the verified upload's decisions in SQLite. Its Go
// transaction and delivery code is exercised by integration tests.
package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
	_ "github.com/mattn/go-sqlite3"
)

const schema = `CREATE TABLE IF NOT EXISTS uploads (
	id TEXT PRIMARY KEY NOT NULL,
	version INTEGER NOT NULL CHECK (typeof(version) = 'integer' AND version >= 0),
	snapshot BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS outbox (
	upload_id TEXT NOT NULL REFERENCES uploads(id),
	version INTEGER NOT NULL,
	action_index INTEGER NOT NULL,
	kind TEXT NOT NULL,
	payload BLOB NOT NULL,
	PRIMARY KEY (upload_id, version, action_index)
);
CREATE TABLE IF NOT EXISTS delivery_claims (
	upload_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	action_index INTEGER NOT NULL,
	token BLOB NOT NULL,
	park_reason TEXT,
	expires_sec INTEGER NOT NULL,
	expires_nsec INTEGER NOT NULL,
	PRIMARY KEY (upload_id, version, action_index),
	FOREIGN KEY (upload_id, version, action_index)
		REFERENCES outbox(upload_id, version, action_index) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS command_receipts (
	upload_id TEXT NOT NULL REFERENCES uploads(id),
	command_id TEXT NOT NULL,
	input TEXT NOT NULL,
	version INTEGER NOT NULL,
	PRIMARY KEY (upload_id, command_id)
);`

type Store struct {
	db      *sql.DB
	options Options
}

// Options configures upload deadlines and outbox leases.
type Options struct {
	AckTimeout    time.Duration    // Defaults to 30 seconds.
	Now           func() time.Time // Defaults to time.Now.
	DeliveryLease time.Duration    // Defaults to one minute.
}

// Open uses an immediate write transaction so competing workers read the latest
// committed version before applying an input.
func Open(path string) (*Store, error) { return OpenWithOptions(path, Options{}) }

func OpenWithOptions(path string, opts Options) (*Store, error) {
	if opts.AckTimeout < 0 {
		return nil, errors.New("negative acknowledgement timeout")
	}
	if opts.AckTimeout == 0 {
		opts.AckTimeout = 30 * time.Second
	}
	if opts.DeliveryLease < 0 {
		return nil, errors.New("negative delivery lease")
	}
	if opts.DeliveryLease == 0 {
		opts.DeliveryLease = time.Minute
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	u.RawQuery = "_busy_timeout=5000&_foreign_keys=on&_synchronous=FULL&_txlock=immediate"
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	s := &Store{db: db, options: opts}
	if err := s.transaction(context.Background(), s.initialize); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) transaction(ctx context.Context, work func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := work(tx); err != nil {
		return err
	}
	return tx.Commit()
}

type Snapshot struct {
	Version int64
	Session upload.Session
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func load(ctx context.Context, db queryer, id string) (Snapshot, error) {
	var snap Snapshot
	var data []byte
	if err := db.QueryRowContext(ctx, "SELECT version, snapshot FROM uploads WHERE id = ?", id).Scan(&snap.Version, &data); err != nil {
		return Snapshot{}, err
	}
	if err := json.Unmarshal(data, &snap.Session); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func (s *Store) Load(ctx context.Context, id string) (Snapshot, error) {
	return load(ctx, s.db, id)
}

// Create stores version zero together with any initial entry actions.
func (s *Store) Create(ctx context.Context, id string) error {
	state, effects := machine.StartEffects(machine.Data{})
	data, err := json.Marshal(upload.Session{State: state})
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO uploads(id, version, snapshot) VALUES (?, 0, ?)", id, data); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, id, 0, effects)
	})
}

// ErrConflict means that another input has already consumed the expected version.
var ErrConflict = errors.New("upload version conflict")

// Apply advances the version once for every accepted submission, including inputs
// the machine ignores. Callers can retry the same expected version after losing a reply.
func (s *Store) Apply(ctx context.Context, id string, expected int64, input machine.Input) error {
	return s.transaction(ctx, func(tx *sql.Tx) error {
		return s.applyExpected(ctx, tx, id, expected, input)
	})
}

func (s *Store) applyExpected(ctx context.Context, tx *sql.Tx, id string, expected int64, input machine.Input) error {
	old, err := load(ctx, tx, id)
	if err != nil {
		return err
	}
	if old.Version != expected {
		return fmt.Errorf("%w: expected %d, found %d", ErrConflict, expected, old.Version)
	}
	return s.advance(ctx, tx, id, old, input)
}

func (s *Store) advance(ctx context.Context, tx *sql.Tx, id string, old Snapshot, input machine.Input) error {
	state, data, effects := machine.StepEffects(old.Session.State, old.Session.Data, input)
	snapshot, err := json.Marshal(upload.Session{State: state, Data: data})
	if err != nil {
		return err
	}
	version := old.Version + 1
	if _, err := tx.ExecContext(ctx, "UPDATE uploads SET version = ?, snapshot = ? WHERE id = ?", version, snapshot, id); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, id, version, effects)
}

func (s *Store) enqueue(ctx context.Context, tx *sql.Tx, id string, version int64, effects []machine.Effect) error {
	for index, effect := range effects {
		var kind string
		switch effect.Kind {
		case machine.ActionSendPart():
			kind = "SendPart"
		case machine.ActionArmTimer():
			kind = "ArmTimer"
			if err := arm(ctx, tx, id, effect.Payload.Attempt, s.options.Now().Add(s.options.AckTimeout)); err != nil {
				return err
			}
		case machine.ActionCancelTimer():
			kind = "CancelTimer"
			if err := disarm(ctx, tx, id, effect.Payload.Attempt); err != nil {
				return err
			}
		case machine.ActionCommit():
			kind = "Commit"
		case machine.ActionAbandon():
			kind = "Abandon"
		default:
			return fmt.Errorf("unknown upload action %v", effect.Kind)
		}
		payload, err := encodePayload(effect.Payload)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO outbox(upload_id, version, action_index, kind, payload) VALUES (?, ?, ?, ?, ?)", id, version, index, kind, payload); err != nil {
			return err
		}
	}
	return nil
}

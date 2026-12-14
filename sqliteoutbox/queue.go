// Package sqliteoutbox delivers a machine's persisted effects in per-instance
// order. Handlers run outside SQL transactions and can receive the same ID again.
package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"time"

	"github.com/franchb/lean-go-fsm/internal/commandblock"
	"github.com/franchb/lean-go-fsm/internal/turn"
	_ "github.com/mattn/go-sqlite3"
)

// The physical column name upload_id is shared with older upload databases.
// Its values are opaque workflow instance IDs.
const schema = `CREATE TABLE IF NOT EXISTS outbox (
	upload_id TEXT NOT NULL REFERENCES "%[1]s"(id),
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
	upload_id TEXT NOT NULL REFERENCES "%[1]s"(id),
	command_id TEXT NOT NULL,
	input TEXT NOT NULL,
	version INTEGER NOT NULL,
	` + outcomeColumn + `,
	` + reasonColumn + `,
	PRIMARY KEY (upload_id, command_id)
);
CREATE TABLE IF NOT EXISTS command_admissions (
    upload_id TEXT NOT NULL REFERENCES "%[1]s"(id),
    sequence INTEGER NOT NULL CHECK(typeof(sequence) = 'integer' AND sequence > 0),
    command_id TEXT NOT NULL CHECK(command_id <> ''),
    input TEXT NOT NULL,
    pending INTEGER NOT NULL CHECK(pending IN (0,1)),
    PRIMARY KEY (upload_id, sequence),
    UNIQUE (upload_id, command_id)
);
CREATE TABLE IF NOT EXISTS fsm_blocked_commands (
    run TEXT PRIMARY KEY NOT NULL,
    command_id TEXT NOT NULL,
    seq INTEGER NOT NULL,
    reason TEXT NOT NULL CHECK(reason <> ''),
    FOREIGN KEY (run, command_id) REFERENCES command_admissions(upload_id, command_id)
);
CREATE INDEX IF NOT EXISTS command_admissions_pending ON command_admissions(upload_id,sequence) WHERE pending=1;
CREATE TABLE IF NOT EXISTS fsm_turns (
    ticket INTEGER PRIMARY KEY AUTOINCREMENT,
    run TEXT UNIQUE NOT NULL
);
INSERT INTO fsm_turns(run)
    SELECT DISTINCT upload_id FROM command_admissions a WHERE pending=1
    AND NOT EXISTS (SELECT 1 FROM fsm_turns t WHERE t.run=a.upload_id)
    ORDER BY upload_id;` + turn.TimerSchema + commandblock.RetrySchema + turn.SQLiteEffects + turn.ArchiveSchema

type Options struct {
	Now           func() time.Time // Defaults to time.Now.
	DeliveryLease time.Duration    // Defaults to one minute.
}

// Queue owns a SQLite connection pool and a decoder for one workflow model.
type Queue[T any] struct {
	db      *sql.DB
	options Options
	decode  func(kind string, payload []byte) (T, error)
}

var tableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Open binds the file's outbox to instanceTable, the application's table with a
// unique text id column. Create that table before enqueueing. Use a separate
// database for each model. decode runs before claiming and must be side-effect free.
func Open[T any](path, instanceTable string, decode func(string, []byte) (T, error), opts Options) (*Queue[T], error) {
	if !tableName.MatchString(instanceTable) {
		return nil, errors.New("invalid outbox instance table name")
	}
	if decode == nil {
		return nil, errors.New("missing outbox payload decoder")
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

	q := &Queue[T]{db: db, options: opts, decode: decode}
	err = q.Transaction(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(fmt.Sprintf(schema, instanceTable)); err != nil {
			return err
		}
		var parent string
		if err := tx.QueryRow(`SELECT "table" FROM pragma_foreign_key_list('outbox') WHERE "from" = 'upload_id' AND "to" = 'id'`).Scan(&parent); err != nil {
			return fmt.Errorf("read outbox instance table: %w", err)
		}
		if parent != instanceTable {
			return fmt.Errorf("outbox belongs to table %q, requested %q", parent, instanceTable)
		}
		if err := migrateParking(tx); err != nil {
			return err
		}
		return migrateOutcomes(tx)
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return q, nil
}

// DB gives the caller access to its model tables in the same database.
func (s *Queue[T]) DB() *sql.DB { return s.db }

// Close releases the queue and its connection pool.
func (s *Queue[T]) Close() error { return s.db.Close() }

// Transaction commits the callback's changes together or rolls them back on error.
func (s *Queue[T]) Transaction(ctx context.Context, work func(*sql.Tx) error) error {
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

// Effect carries an application-defined kind and its encoded payload.
type Effect struct {
	Kind    string
	Payload []byte
}

// Enqueue appends the transition's effects in emission order using the caller's
// transaction on this database. Return any error to the transaction owner.
func (s *Queue[T]) Enqueue(ctx context.Context, tx *sql.Tx, instanceID string, version int64, effects []Effect) error {
	for index, e := range effects {
		if _, err := tx.ExecContext(ctx, "INSERT INTO outbox(upload_id, version, action_index, kind, payload) VALUES (?, ?, ?, ?, ?)", instanceID, version, index, e.Kind, e.Payload); err != nil {
			return err
		}
	}
	if len(effects) > 0 {
		return turn.EnqueueEffects(ctx, tx, instanceID)
	}
	return nil
}

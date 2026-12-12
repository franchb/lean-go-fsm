package service

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"

	_ "github.com/mattn/go-sqlite3"
)

// Ledger simulates an independent idempotent payment and warehouse service.
// Its own database counts physical deliveries and logical operations separately.
type Ledger struct {
	db           *sql.DB
	failShipping bool
}

func OpenLedger(path string, failShipping bool) (*Ledger, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), RawQuery: "_busy_timeout=5000&_synchronous=FULL"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS operations(run TEXT NOT NULL,id TEXT NOT NULL,action TEXT NOT NULL,success INTEGER NOT NULL,attempts INTEGER NOT NULL DEFAULT 1,PRIMARY KEY(run,id))`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Ledger{db, failShipping}, nil
}
func (l *Ledger) Close() error { return l.db.Close() }

func (l *Ledger) Execute(ctx context.Context, run, id, action string) (bool, error) {
	var success bool
	err := l.db.QueryRowContext(ctx, `INSERT INTO operations(run,id,action,success) VALUES(?,?,?,?)
 ON CONFLICT(run,id) DO UPDATE SET attempts=attempts+1 WHERE action=excluded.action RETURNING success`, run, id, action, action != "ship" || !l.failShipping).Scan(&success)
	return success, err
}

func (l *Ledger) Counts(ctx context.Context, run, action string) (attempts, successes int, err error) {
	err = l.db.QueryRowContext(ctx, "SELECT coalesce(sum(attempts),0),coalesce(sum(success),0) FROM operations WHERE run=? AND action=?", run, action).Scan(&attempts, &successes)
	return
}

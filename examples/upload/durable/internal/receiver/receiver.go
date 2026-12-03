// Package receiver models an external service whose logical effect is a durable
// receipt. Its uniqueness constraint deduplicates retries in the receiving database.
package receiver

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"path/filepath"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
)

func Open(path string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs), RawQuery: "_busy_timeout=5000&_synchronous=FULL"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS receipts (
		upload_id TEXT NOT NULL, version INTEGER NOT NULL, action_index INTEGER NOT NULL,
		kind TEXT NOT NULL, payload BLOB NOT NULL, UNIQUE(upload_id, version, action_index)
	)`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func Accept(ctx context.Context, db *sql.DB, d durable.Delivery) error {
	data, err := json.Marshal(d.Data)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO receipts(upload_id, version, action_index, kind, payload)
		VALUES (?, ?, ?, ?, ?) ON CONFLICT(upload_id, version, action_index) DO NOTHING`,
		d.ID.UploadID, d.ID.Version, d.ID.Index, d.Kind, data)
	return err
}

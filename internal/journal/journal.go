// Package journal appends portable workflow history in the writer's transaction.
package journal

import (
	"context"
	"database/sql"
	"encoding/json"
)

// A pre-journal run starts from its last durable snapshot. A missing entry
// within a history is a gap and must never be silently backfilled.
const Schema = `
CREATE TABLE IF NOT EXISTS fsm_history(
 run TEXT NOT NULL REFERENCES fsm_runs(id), version BIGINT NOT NULL,
 checkpoint BYTEA, entry TEXT, PRIMARY KEY(run,version),
 CHECK ((checkpoint IS NULL) <> (entry IS NULL)));
INSERT INTO fsm_history(run,version,checkpoint)
 SELECT id,version,snapshot FROM fsm_runs r
 WHERE NOT EXISTS(SELECT 1 FROM fsm_history h WHERE h.run=r.id)
 ON CONFLICT(run,version) DO NOTHING;
CREATE TABLE IF NOT EXISTS fsm_upgrades(
 run TEXT NOT NULL REFERENCES fsm_runs(id), ordinal BIGINT NOT NULL,
 version BIGINT NOT NULL, name TEXT NOT NULL, prior BYTEA NOT NULL,
 revised BYTEA NOT NULL, PRIMARY KEY(run,ordinal), UNIQUE(run,name));
CREATE TABLE IF NOT EXISTS fsm_history_cuts(
 run TEXT PRIMARY KEY NOT NULL REFERENCES fsm_runs(id), included BIGINT NOT NULL);`

func Start(ctx context.Context, tx *sql.Tx, run string, raw []byte) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO fsm_history(run,version,checkpoint) VALUES($1,0,$2)", run, raw)
	return err
}

// Entry includes even refused decisions and already delivered intents.
type Entry[D any] struct {
	Version, Sequence int64
	ID, Input         string
	Decision          D
}

func Append[D any](ctx context.Context, tx *sql.Tx, run string, e Entry[D]) error {
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO fsm_history(run,version,entry) VALUES($1,$2,$3)", run, e.Version, string(raw))
	return err
}

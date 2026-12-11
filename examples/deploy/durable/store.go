// Package durable commits approval-gated deployments with recoverable command
// receipts. Outbox deliveries carry the approval attempt recorded at emission.
package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/franchb/lean-go-fsm/examples/deploy"
	model "github.com/franchb/lean-go-fsm/examples/deploy/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

type Store struct{ Outbox *sqliteoutbox.Queue[uint64] }

func Open(path string, opts sqliteoutbox.Options) (*Store, error) {
	q, err := sqliteoutbox.Open(path, "deployments", func(_ string, raw []byte) (uint64, error) {
		return strconv.ParseUint(string(raw), 10, 64)
	}, opts)
	if err != nil {
		return nil, err
	}
	_, err = q.DB().Exec(`CREATE TABLE IF NOT EXISTS deployments (
		id TEXT PRIMARY KEY NOT NULL,
		version INTEGER NOT NULL CHECK(typeof(version) = 'integer' AND version >= 0),
		snapshot BLOB NOT NULL
	)`)
	if err != nil {
		q.Close()
		return nil, err
	}
	return &Store{Outbox: q}, nil
}

func (s *Store) Close() error { return s.Outbox.Close() }

func (s *Store) Create(ctx context.Context, id string) error {
	snapshot, err := json.Marshal(deploy.New())
	if err != nil {
		return err
	}
	_, err = s.Outbox.DB().ExecContext(ctx, "INSERT INTO deployments VALUES (?,0,?)", id, snapshot)
	return err
}

type Snapshot struct {
	Version int64
	Session deploy.Session
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func load(ctx context.Context, db queryer, id string) (Snapshot, error) {
	var snap Snapshot
	var raw []byte
	if err := db.QueryRowContext(ctx, "SELECT version, snapshot FROM deployments WHERE id=?", id).Scan(&snap.Version, &raw); err != nil {
		return Snapshot{}, err
	}
	if err := json.Unmarshal(raw, &snap.Session); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func (s *Store) Load(ctx context.Context, id string) (Snapshot, error) {
	return load(ctx, s.Outbox.DB(), id)
}

// ApplyOnce returns the original committed version for an identical request.
// A fresh request checks both the expected version and the deployment guard.
// Rejection leaves its command ID available for another submission.
func (s *Store) ApplyOnce(ctx context.Context, id, commandID string, expected int64, input model.Input) (int64, error) {
	identity, err := commandInput(input)
	if err != nil {
		return 0, err
	}
	return s.Outbox.ApplyOnce(ctx, id, commandID, identity, func(tx *sql.Tx) (int64, error) {
		old, err := load(ctx, tx, id)
		if err != nil {
			return 0, err
		}
		if old.Version != expected {
			return 0, fmt.Errorf("deployment %q is at version %d, expected %d", id, old.Version, expected)
		}
		result := old.Session.Explain(input)
		if !result.Accepted() {
			return 0, fmt.Errorf("deployment %q rejected command: %v", id, result.Reason)
		}
		snapshot, err := json.Marshal(deploy.Session{State: result.State, Data: result.Data})
		if err != nil {
			return 0, err
		}
		version := old.Version + 1
		if _, err := tx.ExecContext(ctx, "UPDATE deployments SET version=?, snapshot=? WHERE id=?", version, snapshot, id); err != nil {
			return 0, err
		}
		effects := make([]sqliteoutbox.Effect, 0, len(result.Effects))
		for _, e := range result.Effects {
			effects = append(effects, sqliteoutbox.Effect{Kind: e.Kind.String(), Payload: strconv.AppendUint(nil, e.Attempt, 10)})
		}
		return version, s.Outbox.Enqueue(ctx, tx, id, version, effects)
	})
}

// Use stable names and decimal arguments so retries survive constructor renumbering.
func commandInput(input model.Input) (string, error) {
	if token, ok := input.AsApprove(); ok {
		return "Approve " + strconv.FormatUint(token, 10), nil
	}
	if token, ok := input.AsCancel(); ok {
		return "Cancel " + strconv.FormatUint(token, 10), nil
	}
	switch input {
	case model.InputPromote():
		return "Promote", nil
	case model.InputRollback():
		return "Rollback", nil
	case model.InputRetire():
		return "Retire", nil
	default:
		return "", errors.New("unknown deployment command")
	}
}

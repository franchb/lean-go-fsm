package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"
)

// CommandOutcome is the decision recorded when an admitted command runs.
type CommandOutcome string

const (
	OutcomePending  CommandOutcome = "pending"
	OutcomeAccepted CommandOutcome = "accepted"
	OutcomeRefused  CommandOutcome = "refused"
	// OutcomeUnknown identifies a committed version-only receipt.
	OutcomeUnknown CommandOutcome = "unknown"
)

// CommandDecision is the version and model decision from the same dispatch.
type CommandDecision struct {
	Version  int64
	Accepted bool
	Reply    string // Optional versioned command response.
	Reason   string // Optional stable public code for a refusal.
}

type receiptResult struct {
	version int64
	outcome CommandOutcome
	reason  string
	reply   string
}

func (d CommandDecision) receipt() receiptResult {
	if d.Accepted {
		return receiptResult{d.Version, OutcomeAccepted, d.Reason, d.Reply}
	}
	return receiptResult{d.Version, OutcomeRefused, d.Reason, d.Reply}
}

const outcomeColumn = `outcome TEXT NOT NULL DEFAULT 'unknown' CHECK(outcome IN ('unknown','accepted','refused'))`

const reasonColumn = "reason TEXT NOT NULL DEFAULT '' CHECK(reason = '' OR outcome = 'refused')"

func migrateOutcomes(tx *sql.Tx) error {
	for _, col := range []struct{ name, decl string }{{"outcome", outcomeColumn}, {"reason", reasonColumn}, {"reply", "reply TEXT NOT NULL DEFAULT ''"}} {
		var exists bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM pragma_table_info('command_receipts') WHERE name = ?)", col.name).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			if _, err := tx.Exec("ALTER TABLE command_receipts ADD COLUMN " + col.decl); err != nil {
				return err
			}
		}
	}
	return nil
}

// LookupCommand polls by ID without registering or dispatching work. A missing
// ID returns false. A synchronous receipt has sequence zero until admitted.
func (s *Queue[T]) LookupCommand(ctx context.Context, instanceID, commandID string) (Admission, bool, error) {
	return lookupCommand(ctx, s.db, instanceID, commandID)
}

func lookupCommand(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, instanceID, commandID string) (Admission, bool, error) {
	a := Admission{InstanceID: instanceID, CommandID: commandID}
	err := db.QueryRowContext(ctx, `SELECT COALESCE(a.sequence,0), COALESCE(r.input,a.input),
		r.version IS NOT NULL, COALESCE(r.version,0), COALESCE(r.outcome,'pending'), COALESCE(r.reason,''),COALESCE(r.reply,'')
		FROM (SELECT ? AS upload_id, ? AS command_id) k
		LEFT JOIN command_admissions a USING (upload_id,command_id)
		LEFT JOIN command_receipts r USING (upload_id,command_id)
		WHERE a.sequence IS NOT NULL OR r.version IS NOT NULL`, instanceID, commandID).
		Scan(&a.Sequence, &a.Input, &a.Committed, &a.Version, &a.Outcome, &a.Reason, &a.Reply)
	if errors.Is(err, sql.ErrNoRows) {
		return Admission{}, false, nil
	}
	if err != nil {
		return Admission{}, false, err
	}
	return a, true, nil
}

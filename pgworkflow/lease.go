package pgworkflow

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

// Claim is the oldest unacknowledged action of one run. Use (Run,Version,Index)
// for downstream idempotency. Token changes on every lease attempt.
type Claim struct {
	Run     string
	Version int64
	Index   int
	Effect
	Token   int64
	Expires time.Time
}

// ClaimNext uses the database clock. A leased or locked head blocks its
// successors. A false result means no claimable head at this instant.
func ClaimNext(ctx context.Context, db *sql.DB, lease time.Duration) (Claim, bool, error) {
	if lease < time.Microsecond {
		return Claim{}, false, errors.New("lease must be at least one microsecond")
	}
	var c Claim
	err := db.QueryRowContext(ctx, `WITH candidate AS (
 SELECT e.run,e.version,e.idx FROM fsm_effects e JOIN fsm_effect_turns t ON t.run=e.run
 WHERE (e.expires IS NULL OR e.expires<=clock_timestamp())
 AND NOT EXISTS (SELECT 1 FROM fsm_effects p WHERE p.run=e.run AND (p.version,p.idx)<(e.version,e.idx))
 ORDER BY t.ticket LIMIT 1 FOR UPDATE OF e,t SKIP LOCKED), leased AS (
 UPDATE fsm_effects f SET token=f.token+1,expires=clock_timestamp()+$1 * interval '1 microsecond'
 FROM candidate c WHERE (f.run,f.version,f.idx)=(c.run,c.version,c.idx)
 RETURNING f.run,f.version,f.idx,f.kind,f.payload,f.token,f.expires), rotated AS (
 UPDATE fsm_effect_turns t SET ticket=DEFAULT FROM leased l WHERE t.run=l.run RETURNING t.run)
 SELECT l.run,l.version,l.idx,l.kind,l.payload,l.token,l.expires FROM leased l JOIN rotated USING(run)`, lease.Microseconds()).Scan(
		&c.Run, &c.Version, &c.Index, &c.Kind, &c.Payload, &c.Token, &c.Expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Claim{}, false, nil
	}
	if err != nil {
		return Claim{}, false, err
	}
	return c, true, nil
}

// Ack removes only the claim with a matching unexpired token.
func Ack(ctx context.Context, db *sql.DB, c Claim) (bool, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// Serialize retirement of the last ticket with concurrent enqueue.
	var lock int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM fsm_runs WHERE id=$1 FOR UPDATE", c.Run).Scan(&lock); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM fsm_effects WHERE run=$1 AND version=$2 AND idx=$3 AND token=$4 AND expires>clock_timestamp()`, c.Run, c.Version, c.Index, c.Token)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n != 1 {
		return false, err
	}
	if err := turn.Postgres.DrainEffects(ctx, tx, c.Run); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// Load reads the last committed version and snapshot.
func Load(ctx context.Context, db *sql.DB, run string) (int64, []byte, error) {
	var version int64
	var raw []byte
	err := db.QueryRowContext(ctx, "SELECT version,snapshot FROM fsm_runs WHERE id=$1", run).Scan(&version, &raw)
	return version, raw, err
}

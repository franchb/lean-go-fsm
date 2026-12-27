//go:build checkpointoracle

package checkpoint

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
)

// See tests/checkpoint/Oracle.lean. Read the public observations at each
// boundary, including the period where neither cursor can be assumed.
func TestLeanCheckpointOracle(t *testing.T) {
	file, err := os.Open(os.Getenv("CHECKPOINT_ORACLE"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	seen := make(map[string]bool)
	rows := bufio.NewScanner(file)
	for rows.Scan() {
		fields := strings.Fields(rows.Text())
		if len(fields) != 9 || len(fields[0]) != 3 {
			t.Fatal(rows.Text())
		}
		key := strings.Join(fields[:3], " ")
		if seen[key] {
			t.Fatalf("duplicate case %s", key)
		}
		seen[key] = true
		t.Run(key, func(t *testing.T) {
			compareHistory(t, fields)
		})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4*4*4*2*4 {
		t.Fatalf("expected 512 histories, got %d", len(seen))
	}
}

func compareHistory(t *testing.T, fields []string) {
	r := New(7, 5, 0)
	load(t, r, Occurrence{10, 1}, Occurrence{20, 2}, Occurrence{30, 3})
	tickets := []Ticket{issue(t, r, 10, true), issue(t, r, 20, true), issue(t, r, 30, true)}
	for _, i := range []int{2, 0, 1} {
		if symbol := fields[0][i]; symbol != '-' {
			result := map[byte]Receipt{'C': Confirmed, 'T': TimedOut, 'F': Failed}[symbol]
			if !r.Receive(tickets[i], result) {
				t.Fatalf("unexpected receipt %c at %d", symbol, i)
			}
		}
	}
	comparePosition(t, r, "proposal", fields[3])
	policy, ok := map[string]Policy{"prefix": ReadyPrefix, "whole": WholeBatch}[fields[1]]
	result, valid := map[string]SaveResult{
		"ok": SaveConfirmed, "failed": SaveFailed, "lost-old": SaveUnknown, "lost-new": SaveUnknown,
	}[fields[2]]
	if !ok || !valid {
		t.Fatal(fields)
	}
	stored, err := compareSave(t, r, policy, result, fields[2], fields[7], fields[8])
	comparePosition(t, r, "reply", fields[4])
	if err == ErrUnknown {
		if err := r.ReadBack(7, stored); err != nil {
			t.Fatal(err)
		}
	}
	comparePosition(t, r, "settled", fields[5])
	r.Receive(tickets[1], Confirmed)
	comparePosition(t, r, "late B", fields[6])
}

// Observe the store at its boundary, independently of the reader's state.
func compareSave(t *testing.T, r *Reader, policy Policy, result SaveResult, outcome, wantWrite, wantStored string) (uint64, error) {
	t.Helper()
	stored := uint64(5)
	var writes []string
	err := r.Save(policy, func(pos uint64) SaveResult {
		writes = append(writes, fmt.Sprint(pos))
		if outcome == "ok" || outcome == "lost-new" {
			stored = pos
		}
		return result
	})
	wantErr := map[SaveResult]error{SaveConfirmed: nil, SaveFailed: ErrSaveFailed, SaveUnknown: ErrUnknown}[result]
	if wantWrite == "-" {
		wantWrite, wantErr = "", ErrNoAdvance
	}
	if strings.Join(writes, ",") != wantWrite || fmt.Sprint(stored) != wantStored || err != wantErr {
		t.Fatalf("writes %v, stored %d, err %v, want [%s], %s, %v", writes, stored, err, wantWrite, wantStored, wantErr)
	}
	return stored, err
}

func comparePosition(t *testing.T, r *Reader, stage, want string) {
	t.Helper()
	saved, known := r.Saved()
	p, prefix := r.Proposal(ReadyPrefix)
	w, whole := r.Proposal(WholeBatch)
	got := fmt.Sprintf("%d/%d/%d", saved, p, w)
	if !known && saved == 0 && p == 0 && w == 0 {
		got = "unknown"
	}
	if known != (want != "unknown") || got != want || prefix != (p > saved) || whole != (w > saved) {
		t.Fatalf("%s: got %s (known %t, advance %t/%t), want %s", stage, got, known, prefix, whole, want)
	}
}

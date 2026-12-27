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
		if len(fields) != 7 || len(fields[0]) != 3 {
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
	stored := uint64(5)
	err := r.Save(policy, func(pos uint64) SaveResult {
		if fields[2] == "ok" || fields[2] == "lost-new" {
			stored = pos
		}
		return result
	})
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

func comparePosition(t *testing.T, r *Reader, stage, want string) {
	t.Helper()
	saved, known := r.Saved()
	p, prefix := r.Proposal(ReadyPrefix)
	w, whole := r.Proposal(WholeBatch)
	got := fmt.Sprintf("%d/%d/%d", saved, p, w)
	if !known && saved == 0 && p == 0 && w == 0 {
		got = "unknown"
	}
	if got != want || prefix != (p > saved) || whole != (w > saved) {
		t.Fatalf("%s: got %s (advance %t/%t), want %s", stage, got, prefix, whole, want)
	}
}

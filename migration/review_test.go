package migration_test

import (
	"github.com/franchb/lean-go-fsm/migration"
	"strings"
	"testing"
)

func TestReviewCopiesAndChecksJournalCuts(t *testing.T) {
	next := strings.ReplaceAll(oldExport, "Job.State.A", "Job.State.C")
	saved := []byte("saved")
	journal := []string{"consume"}
	adapter := func(name string) migration.Replay {
		return func(b []byte, j []string) ([]migration.View, error) {
			if string(b) != "saved" || j[0] != "consume" {
				t.Fatal("input alias")
			}
			b[0] = 0
			j[0] = ""
			return []migration.View{{State: name}, {State: "Job.State.B"}}, nil
		}
	}
	check := func(replay migration.Replay) migration.Finding {
		return migration.Review([]byte(oldExport), []byte(next), []byte(renameJSON), saved, journal, adapter("Job.State.A"), replay).History
	}
	if r := check(adapter("Job.State.C")); r.Status != migration.Match || string(saved) != "saved" || journal[0] != "consume" {
		t.Fatal(r)
	}
	if r := check(adapter("unknown")); r.Status != migration.Unsupported {
		t.Fatal(r)
	}
	if r := check(func([]byte, []string) ([]migration.View, error) { return nil, nil }); r.Status != migration.Unsupported {
		t.Fatal(r)
	}
}

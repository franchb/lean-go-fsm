package executor_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	m "example.org/executor/machine"
	v2 "example.org/executor/upgraded"
	"github.com/franchb/lean-go-fsm/fsmtest"
	"github.com/franchb/lean-go-fsm/gotable"
)

func declaration(t *testing.T, path string) gotable.Table[string, string, string] {
	t.Helper()
	doc, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	table, err := gotable.Read(bytes.NewReader(doc))
	if err != nil || table.Executor == nil {
		t.Fatalf("expected executor in %s: %v", path, err)
	}
	return table
}

func paused(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	db := setup(t, path)
	if _, err := db.Exec("ALTER TABLE subscription ADD COLUMN plan BLOB"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if stop, err := crashWorker(t.Context(), path, "bulk", afterAck, "TestDurableWorker"); err != nil || stop.Point != afterAck {
		t.Fatal(stop, err)
	}
	return openStore(t, path)
}

func TestUpgradeDuringDelivery(t *testing.T) {
	db := paused(t)
	const provider = "sub/bulk/0/NotifyProvider"
	checkBulk(t, db, 1, 1, provider)
	original := loadPlan(t, db)
	// Decode the unchanged serialized plan with the new generated package.
	var restored v2.EffectPlan
	if err := json.Unmarshal(planBytes(t, &original), &restored); err != nil {
		t.Fatal(err)
	}
	if err := restored.Validate(); err != nil {
		t.Fatal(err)
	}
	previous := declaration(t, "declaration.json")
	next := declaration(t, "effective.json")
	payloads := func() [][]byte { return [][]byte{[]byte("provider"), []byte("alice")} }
	snapshot := func() gotable.DecodedPlan {
		return gotable.DecodedPlan{Plan: gotable.EffectPlan(restored), Arguments: payloads()}
	}
	before := []gotable.DecodedPlan{{Plan: gotable.EffectPlan(original), Arguments: payloads()}}
	for name, edit := range map[string]func(*gotable.DecodedPlan){
		"dropped":     func(p *gotable.DecodedPlan) { p.Plan.Actions = p.Plan.Actions[:1]; p.Arguments = p.Arguments[:1] },
		"recipient":   func(p *gotable.DecodedPlan) { p.Arguments[1] = []byte("bob") },
		"renumbered":  func(p *gotable.DecodedPlan) { p.Plan.Operation = "other" },
		"resurrected": func(p *gotable.DecodedPlan) { p.Plan.Next = 0 },
		"skipped":     func(p *gotable.DecodedPlan) { p.Plan.Next = 2 },
		"reordered":   func(p *gotable.DecodedPlan) { p.Plan.Actions = []string{p.Plan.Actions[1], p.Plan.Actions[0]} },
	} {
		candidate := snapshot()
		edit(&candidate)
		if _, err := gotable.UpgradeWithPlans(previous, next, before, []gotable.DecodedPlan{candidate}); !errors.Is(err, gotable.ErrIncompatible) {
			t.Fatal(name, err)
		}
	}
	collision := []gotable.DecodedPlan{snapshot(), snapshot()}
	if _, err := gotable.UpgradeWithPlans(previous, next, collision, collision); !errors.Is(err, gotable.ErrIncompatible) {
		t.Fatal("duplicate key", err)
	}
	if _, err := gotable.UpgradeWithPlans(previous, next, before, []gotable.DecodedPlan{snapshot()}); err != nil {
		t.Fatal(err)
	}
	done, err := restored.DeliverNext(t.Context(), func(key v2.DeliveryKey) v2.ExternalHandlers {
		id := fmt.Sprintf("%s/%s/%d", key.Workflow, key.Operation, key.Ordinal)
		return &command{db: db, id: id, attempts: [][]fsmtest.ExecutionStep{nil}}
	})
	if err != nil {
		t.Fatal(err)
	}
	savePlan(t, db, &original, m.EffectPlan(done))
	checkBulk(t, db, 2, 2, provider, "sub/bulk/1/NotifyOwner")
}

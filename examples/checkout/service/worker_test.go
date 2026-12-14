package service

import (
	"path/filepath"
	"testing"
	"time"

	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestWorkerIsolatesUnreadableOrder(t *testing.T) {
	ctx := t.Context()
	s, err := w.SQLite(ctx, filepath.Join(t.TempDir(), "orders.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	raw, err := initial()
	if err != nil {
		t.Fatal(err)
	}
	old := commands
	old.Schema = "checkout/v0"
	for _, tc := range []struct {
		run string
		api w.Contract[command, Reply]
	}{{"A", old}, {"B", commands}} {
		if err := s.Create(ctx, tc.run, raw); err != nil {
			t.Fatal(err)
		}
		wire, err := tc.api.Command(command{Kind: "ship"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Admit(ctx, tc.run, "ship", wire); err != nil {
			t.Fatal(err)
		}
	}
	worker := Worker{Store: s, Lease: time.Minute}
	for range 2 {
		if ok, err := worker.Once(ctx); !ok || err != nil {
			t.Fatal("worker stalled", ok, err)
		}
	}
	if r, err := s.Lookup(ctx, "A", "ship"); err != nil || r.Committed {
		t.Fatal(r, err)
	}
	if r, err := s.Lookup(ctx, "B", "ship"); err != nil || !r.Committed || r.Accepted || r.Reason != "not-ready" {
		t.Fatal(r, err)
	}
}

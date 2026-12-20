package fsmtest

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestRevisionOrders(t *testing.T) {
	// The revision has no ordering and the prefix already has a commit.
	type token struct{ opaque string }
	start := Observation{State: "open", Actions: []string{"setup"}}
	a := Observation{State: "a", Actions: []string{"setup", "a"}}
	b := Observation{State: "b", Actions: []string{"setup", "b"}}
	pair := [2]RevisionCommand{
		{ID: "1", Event: "a", Reply: "a", After: a, Retry: RevisionRetry{After: b}},
		{ID: "2", Event: "b", Reply: "b", After: b, Retry: RevisionRetry{After: a}},
	}
	var winners []string
	err := CheckRevisions(start, pair, func() RevisionAdapter[token] {
		var mu sync.Mutex
		snap := RevisionSnapshot[token]{Observation: start, Revision: token{"z"}, Commits: []string{"setup"}}
		return RevisionAdapter[token]{
			Observe: func() (RevisionSnapshot[token], error) { return snap, nil },
			Restart: func() error { winners = append(winners, snap.State); return nil },
			Send: func(id, event string, rev token) (RevisionReply, error) {
				mu.Lock()
				defer mu.Unlock()
				if slices.Contains(snap.Commits, id) {
					return RevisionReply{Handled: true, Reply: event}, nil
				}
				if rev != snap.Revision {
					return RevisionReply{Stale: true}, nil
				}
				if snap.State != "open" {
					return RevisionReply{}, nil
				}
				snap.Revision = token{"k"}
				snap.Commits = append(snap.Commits, id)
				snap.State = event
				snap.Actions = append(snap.Actions, event)
				return RevisionReply{Handled: true, Reply: event}, nil
			},
		}
	})
	if err != nil || len(winners) != 3 || winners[0] != "a" || winners[1] != "b" {
		t.Fatalf("winners %v: %v", winners, err)
	}
}

func TestInvalidRevisionAdapter(t *testing.T) {
	start := Observation{State: "open"}
	after := Observation{State: "done"}
	first := RevisionCommand{ID: "1", Event: "take", After: after, Retry: RevisionRetry{After: after}}
	pair := [2]RevisionCommand{first, first}
	var h RevisionAdapter[int]
	check := func(want string) {
		t.Helper()
		if err := CheckRevisions(start, pair, func() RevisionAdapter[int] { return h }); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	check("distinct command IDs")
	pair[1].ID = "2"
	check("callback")
	h.Restart = func() error { return nil }
	h.Observe = func() (RevisionSnapshot[int], error) { return RevisionSnapshot[int]{Observation: start}, nil }
	h.Send = func(string, string, int) (RevisionReply, error) { return RevisionReply{}, errors.New("offline") }
	check("offline")
}

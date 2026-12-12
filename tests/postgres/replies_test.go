package postgres_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload"
	u "github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestTypedReplies(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		s := reopen()
		session, _ := upload.Start()
		raw, err := json.Marshal(session)
		if err != nil {
			t.Fatal(err)
		}
		const run = "upload"
		if err := s.Create(ctx, run, raw); err != nil {
			t.Fatal(err)
		}
		api := u.Commands()
		if _, err := api.Command(u.Command{Kind: "pause", Attempt: 1}); err == nil {
			t.Fatal("ignored extra argument")
		}
		steps := []u.Command{
			{Kind: "begin", Part: 42}, {Kind: "sent", Attempt: 7}, {Kind: "pause"}, {Kind: "resume", Attempt: 8},
			{Kind: "ack", Part: 42, Attempt: 7}, {Kind: "pause"}, {Kind: "resume", Attempt: 9}, {Kind: "ack", Part: 42, Attempt: 9},
		}
		var saved []w.Receipt
		var intents int
		for i, c := range steps {
			wire, err := api.Command(c)
			if err != nil {
				t.Fatal(err)
			}
			id := fmt.Sprint(i)
			a, err := s.Admit(ctx, run, id, wire)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := api.Response(a); err == nil {
				t.Fatal("typed a pending command")
			}
			if i == 4 {
				broken := api
				broken.Schema = "upload/v2"
				if _, ok, err := s.ConsumeAny(ctx, broken.Step); ok || err == nil {
					t.Fatal("dispatched incompatible schema")
				}
				if pending, err := s.Lookup(ctx, run, id); err != nil || pending != a {
					t.Fatal(pending, err)
				}
			}
			expected, err := api.Step(raw, wire)
			if err != nil {
				t.Fatal(err)
			}
			intents += len(expected.Effects)
			raw = expected.Snapshot
			r, ok, err := s.ConsumeAny(ctx, api.Step)
			if err != nil || !ok || r.Reply != expected.Reply || r.Version != int64(i+1) {
				t.Fatal(r, err)
			}
			saved = append(saved, r)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s = reopen()
		for _, i := range []int{4, 5, 7} {
			old := saved[i]
			r, err := s.Admit(ctx, run, old.ID, old.Input)
			if err != nil || r != old {
				t.Fatal("reply changed", r, err)
			}
			if looked, err := s.Lookup(ctx, run, r.ID); err != nil || looked != old {
				t.Fatal(looked, err)
			}
			reply, err := api.Response(r)
			if err != nil || reply.Reason != r.Reason {
				t.Fatal(reply, err)
			}
			if i == 4 && (r.Accepted || reply.Reason != "stale-ack" || reply.ExpectedAttempt != 8) {
				t.Fatal(reply)
			}
			if i == 5 && (!r.Accepted || reply.ExpectedAttempt != 8 || reply.State != m.StatePausedAfterAwaitingAck()) {
				t.Fatal(reply)
			}
			if i == 7 && (!r.Accepted || reply.ExpectedAttempt != 9 || reply.State != m.StateDoneAfterAwaitingAck()) {
				t.Fatal(reply)
			}
		}
		if _, err := s.Admit(ctx, run, saved[4].ID, saved[7].Input); !errors.Is(err, w.ErrReuse) {
			t.Fatal(err)
		}
		if _, ok, err := s.ConsumeAny(ctx, api.Step); err != nil || ok {
			t.Fatal(ok, err)
		}
		if v, b, err := s.Load(ctx, run); err != nil || v != 8 || string(b) != string(raw) {
			t.Fatal(v, err)
		}
		count := 0
		for {
			c, ok, err := s.ClaimNext(ctx, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			if !ok {
				break
			}
			count++
			if ack, err := s.Ack(ctx, c); !ack || err != nil {
				t.Fatal(ack, err)
			}
		}
		if count != intents || count == 0 {
			t.Fatal(count, intents)
		}
	})
}

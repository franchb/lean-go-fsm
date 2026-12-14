package postgres_test

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
	"testing"
	"time"

	app "github.com/franchb/lean-go-fsm/examples/checkout/service"
	w "github.com/franchb/lean-go-fsm/workflow"
)

// The recipient has committed but the worker never received the answer.
type lostAnswer struct{ *app.Ledger }

var errLostAnswer = errors.New("lost processor reply")

func (l lostAnswer) Execute(ctx context.Context, run, id, kind string) (bool, error) {
	if _, err := l.Ledger.Execute(ctx, run, id, kind); err != nil {
		return false, err
	}
	return false, errLostAnswer
}

func TestCancelCheckout(t *testing.T) {
	stores(t, func(t *testing.T, reopen func() w.Store) {
		ctx := t.Context()
		l, err := app.OpenLedger(filepath.Join(t.TempDir(), "ledger.db"), false)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		s := reopen()
		var h http.Handler = app.Handler(s)
		worker := app.Worker{Store: s, Processor: l, Lease: time.Minute}
		process := func() {
			t.Helper()
			if ok, err := worker.Once(ctx); err != nil || !ok {
				t.Fatal(ok, err)
			}
		}
		for _, tc := range []struct {
			run    string
			before int
			undo   []string
		}{
			{"cancel-created", 0, nil},
			{"cancel-charge", 1, []string{"refund"}},
			{"cancel-reserve", 2, []string{"release", "refund"}},
			{"cancel-ready", 3, []string{"release", "refund"}},
		} {
			base := "/orders/" + tc.run
			request(t, h, "POST", base, 201, nil)
			if tc.before > 0 {
				request(t, h, "POST", base+"/pay/p", 202, nil)
				for i := 1; i <= tc.before; i++ {
					if i == tc.before && i < 3 {
						worker.Processor = lostAnswer{l}
						worker.Lease = 100 * time.Millisecond
						if _, err := worker.Once(ctx); !errors.Is(err, errLostAnswer) {
							t.Fatal(err)
						}
						worker.Processor, worker.Lease = l, time.Minute
					} else {
						process()
					}
				}
			}
			request(t, h, "POST", base+"/cancel/c", 202, nil)
			process()
			var receipt app.Receipt
			request(t, h, "POST", base+"/cancel/c", 200, &receipt)
			if !receipt.Accepted || receipt.Reply == nil {
				t.Fatal(receipt)
			}
			if tc.before == 1 || tc.before == 2 {
				if receipt.Reply.Phase != "cancelling" {
					t.Fatal(receipt.Reply)
				}
				time.Sleep(125 * time.Millisecond)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = reopen()
			h = app.Handler(s)
			worker.Store = s
			request(t, h, "POST", base+"/pay/retry", 202, nil)
			request(t, h, "POST", base+"/ship/late", 202, nil)
			for range 10 {
				ok, err := worker.Once(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if !ok {
					break
				}
			}
			var snap app.Snapshot
			request(t, h, "GET", base, 200, &snap)
			if snap.Phase != "cancelled" || snap.Pending != "" || !snap.Complete() || !slices.Equal(snap.Undone, tc.undo) {
				t.Fatal(tc.run, snap)
			}
			for _, cmd := range []string{"retry", "late"} {
				var r app.Receipt
				request(t, h, "GET", base+"/receipts/"+cmd, 200, &r)
				if r.Accepted || !r.Committed {
					t.Fatal(r)
				}
			}
			var again app.Receipt
			request(t, h, "POST", base+"/cancel/c", 200, &again)
			if again.Version != receipt.Version || again.Reply == nil || *again.Reply != *receipt.Reply {
				t.Fatal(again)
			}
			for _, kind := range []string{"charge", "reserve", "ship", "release", "refund"} {
				want := 0
				if slices.Contains(tc.undo, kind) || kind == "charge" && tc.before > 0 || kind == "reserve" && tc.before >= 2 {
					want = 1
				}
				if _, got, err := l.Counts(ctx, tc.run, kind); err != nil || got != want {
					t.Fatal(tc.run, kind, got, err)
				}
			}
		}
	})
}

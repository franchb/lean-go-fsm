package postgres_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	app "github.com/franchb/lean-go-fsm/examples/checkout/service"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	w "github.com/franchb/lean-go-fsm/workflow"
)

func checkoutDB(t *testing.T, driver, path string) w.Store {
	t.Helper()
	var s w.Store
	var err error
	if driver == "postgres" {
		s, err = w.Postgres(t.Context(), open(t))
	} else {
		s, err = w.SQLite(t.Context(), path)
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

type pausedProcessor struct {
	*app.Ledger
	stopAt string
}

func (p pausedProcessor) Execute(ctx context.Context, run, key, action string) (bool, error) {
	ok, err := p.Ledger.Execute(ctx, run, key, action)
	if err == nil && action == p.stopAt {
		fmt.Println("committed", action)
		<-ctx.Done()
		return false, ctx.Err()
	}
	return ok, err
}

// Before pausing on refund, the worker must finish and acknowledge ship and
// release. Allow time for those database writes under the race detector.
const checkoutWorkerLease = 2 * time.Second

// Run in a separate process. The parent terminates it only after observing
// the durable processor commit and before the result enters the mailbox.
func TestCheckoutWorkerChild(t *testing.T) {
	action := os.Getenv("CHECKOUT_WORKER_CHILD")
	if action == "" {
		return
	}
	db := checkoutDB(t, os.Getenv("CHECKOUT_TEST_DRIVER"), os.Getenv("CHECKOUT_TEST_DB"))
	l, err := app.OpenLedger(os.Getenv("CHECKOUT_TEST_LEDGER"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	worker := app.Worker{Store: db, Processor: pausedProcessor{l, action}, Lease: checkoutWorkerLease}
	for range 10 {
		if ok, err := worker.Once(t.Context()); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	t.Fatal("did not reach crash window")
}

func crash(t *testing.T, driver, path, ledger, action string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestCheckoutWorkerChild$")
	cmd.Env = append(os.Environ(), "CHECKOUT_WORKER_CHILD="+action, "CHECKOUT_TEST_DRIVER="+driver, "CHECKOUT_TEST_DB="+path, "CHECKOUT_TEST_LEDGER="+ledger)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(stdout)
	found := false
	for lines.Scan() {
		if lines.Text() == "committed "+action {
			found = true
			break
		}
		t.Log(lines.Text())
	}
	if !found {
		t.Fatal("worker did not commit", action, cmd.Wait())
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("worker was not killed")
	}
	// The killed worker's claim survives its process. Let it expire before recovery.
	time.Sleep(checkoutWorkerLease + 25*time.Millisecond)
}

func request(t *testing.T, h http.Handler, method, path string, status int, body any) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	if rec.Code != status {
		t.Fatalf("%s %s returned %d: %s", method, path, rec.Code, rec.Body.String())
	}
	if body != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), body); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckoutRecovery(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			root := t.TempDir()
			path, ledger := filepath.Join(root, "db"), filepath.Join(root, "processor")
			store := checkoutDB(t, driver, path)
			handler := app.Handler(store)
			const base = "/orders/cart"
			request(t, handler, "POST", base, 201, nil)
			request(t, handler, "POST", base+"/ok/forged", 400, nil)
			request(t, handler, "POST", base+"/pay/p", 202, nil)
			request(t, handler, "POST", base+"/ship/early", 202, nil)
			request(t, handler, "POST", base+"/ship/p", 409, nil)
			var b w.Backlog
			request(t, handler, "GET", "/metrics", 200, &b)
			if b.Commands != 2 {
				t.Fatal(b)
			}
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			crash(t, driver, path, ledger, "charge")
			store = checkoutDB(t, driver, path)
			handler = app.Handler(store)
			l, err := app.OpenLedger(ledger, true)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			worker := app.Worker{Store: store, Processor: l, Lease: time.Minute}
			drain := func() {
				t.Helper()
				for range 12 {
					ok, err := worker.Once(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					if !ok {
						return
					}
				}
				t.Fatal("did not drain")
			}
			var snap app.Snapshot
			request(t, handler, "GET", base, 200, &snap)
			if snap.Phase != "charging" || len(snap.Confirmed) != 0 {
				t.Fatal(snap)
			}
			drain()
			var receipt app.Receipt
			request(t, handler, "GET", base+"/receipts/early", 200, &receipt)
			if receipt.Accepted || receipt.Reply == nil || receipt.Reply.Reason != "not-ready" {
				t.Fatal(receipt)
			}
			request(t, handler, "POST", base+"/pay/p", 200, &receipt)
			if !receipt.Accepted || receipt.Version != 1 || receipt.Reply.Phase != "charging" {
				t.Fatal(receipt)
			}
			request(t, handler, "GET", base, 200, &snap)
			if snap.Phase != "ready" || !slices.Equal(snap.Confirmed, []string{"refund", "release"}) {
				t.Fatal(snap)
			}
			request(t, handler, "POST", base+"/ship/s", 202, nil)
			if err := store.Close(); err != nil {
				t.Fatal(err)
			}
			crash(t, driver, path, ledger, "refund")
			store = checkoutDB(t, driver, path)
			handler = app.Handler(store)
			worker.Store = store
			request(t, handler, "GET", base, 200, &snap)
			if snap.Phase != "rollback" || !slices.Equal(snap.Undone, []string{"release"}) {
				t.Fatal(snap)
			}
			drain()
			request(t, handler, "GET", base+"/receipts/s", 200, &receipt)
			if !receipt.Committed || !receipt.Accepted || receipt.Reply.Phase != "shipping" {
				t.Fatal(receipt)
			}
			request(t, handler, "GET", base, 200, &snap)
			if snap.Phase != "cancelled" || snap.Pending != "" || snap.State != order.StateCancelled() || !slices.Equal(snap.Undone, []string{"release", "refund"}) {
				t.Fatal(snap)
			}
			for _, c := range []struct {
				action         string
				tries, success int
			}{{"charge", 2, 1}, {"reserve", 1, 1}, {"ship", 1, 0}, {"release", 1, 1}, {"refund", 2, 1}} {
				a, n, err := l.Counts(t.Context(), "cart", c.action)
				if err != nil || a != c.tries || n != c.success {
					t.Fatal(c.action, a, n, err)
				}
			}
			request(t, handler, "GET", "/metrics", 200, &b)
			if b != (w.Backlog{}) {
				t.Fatal(b)
			}
		})
	}
}

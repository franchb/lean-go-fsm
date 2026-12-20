package checkout_test

import (
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"example.org/fsm-consumer/checkout"
	"github.com/franchb/lean-go-fsm/examples/order/durable"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

//go:embed testdata/order-complete.json
var orderFixtures []byte

var events = []order.Event{
	order.EventPay(), order.EventShip(), order.EventDeliver(), order.EventCancel(), order.EventRefund(),
}

func orderSpec(t *testing.T, data []byte) *fsmtest.Spec {
	t.Helper()
	var names []string
	for _, event := range events {
		names = append(names, event.String())
	}
	spec, err := fsmtest.Parse(data, "Order", order.Initial().String(), names...)
	if err != nil {
		t.Fatal(err)
	}
	return spec
}

func TestCheckoutSDK(t *testing.T) {
	fsmtest.Check(t, orderSpec(t, orderFixtures), httpAdapter,
		fsmtest.AllTransitions(), fsmtest.RefusedCommands(), fsmtest.ConcurrentCommands())
}

func httpAdapter(*testing.T) fsmtest.Adapter {
	var log []string
	handler := checkout.NewHandler(func(a order.Action) { log = append(log, a.String()) })
	return fsmtest.Adapter{
		Send: func(_, event string) (bool, error) {
			path := "/" + strings.ToLower(strings.TrimPrefix(event, "Order.Event."))
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
			switch w.Code {
			case http.StatusOK:
				return true, nil
			case http.StatusConflict:
				return false, nil
			default:
				return false, fmt.Errorf("POST %s: %d", path, w.Code)
			}
		},
		Observe: func() (fsmtest.Observation, error) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/state", nil))
			if w.Code != http.StatusOK {
				return fsmtest.Observation{}, fmt.Errorf("GET /state: %d", w.Code)
			}
			return fsmtest.Observation{State: w.Body.String(), Actions: log}, nil
		},
	}
}

func TestDurableSDK(t *testing.T) {
	fsmtest.Check(t, orderSpec(t, orderFixtures), sqliteAdapter, fsmtest.RestartAndRetry())
}

func sqliteAdapter(t *testing.T) fsmtest.Adapter {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "order.db")
	store, err := durable.Open(path, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if store != nil {
			store.Close()
		}
	})
	if err := store.Create(ctx, "checkout", 500); err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]order.Event)
	for _, e := range events {
		byName[e.String()] = e
	}
	receipts := map[string]sqliteoutbox.Admission{}
	return fsmtest.Adapter{
		Restart: func() error {
			if err := store.Close(); err != nil {
				return err
			}
			store, err = durable.Open(path, sqliteoutbox.Options{})
			return err
		},
		Send: func(id, name string) (bool, error) {
			event, ok := byName[name]
			if !ok {
				return false, fmt.Errorf("unknown event %s", name)
			}
			return dispatch(ctx, store, receipts, id, event)
		},
		Observe: func() (fsmtest.Observation, error) { return observe(ctx, store, len(receipts)) },
	}
}

func dispatch(ctx context.Context, store *durable.Store, receipts map[string]sqliteoutbox.Admission, id string, event order.Event) (bool, error) {
	a, err := store.Admit(ctx, "checkout", id, event)
	if err != nil {
		return false, err
	}
	if saved, ok := receipts[id]; ok {
		if saved != a {
			return false, fmt.Errorf("retry returned %+v, want %+v", a, saved)
		}
	} else {
		var consumed bool
		a, consumed, err = store.ConsumeNext(ctx, "checkout")
		if err != nil {
			return false, err
		}
		if !consumed || !a.Committed || a.CommandID != id {
			return false, fmt.Errorf("unexpected receipt %+v", a)
		}
		receipts[id] = a
	}
	switch a.Outcome {
	case sqliteoutbox.OutcomeAccepted:
		return true, nil
	case sqliteoutbox.OutcomeRefused:
		return false, nil
	default:
		return false, fmt.Errorf("unknown decision %+v", a)
	}

}

func observe(ctx context.Context, store *durable.Store, versions int) (fsmtest.Observation, error) {
	s, err := store.Load(ctx, "checkout")
	if err != nil {
		return fsmtest.Observation{}, err
	}
	if s.Version != int64(versions) {
		return fsmtest.Observation{}, fmt.Errorf("version %d with %d receipts", s.Version, versions)
	}
	out := fsmtest.Observation{State: s.State.String()}
	rows, err := store.Outbox.DB().QueryContext(ctx, "SELECT kind FROM outbox WHERE upload_id='checkout' ORDER BY version,action_index")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var action string
		if err := rows.Scan(&action); err != nil {
			return out, err
		}
		out.Actions = append(out.Actions, action)
	}
	return out, rows.Err()
}

//go:embed testdata/order-two-commands.json
var pairFixtures []byte

func TestCheckoutSDKPairs(t *testing.T) {
	spec := orderSpec(t, pairFixtures)
	if spec.TestedCommands() != 2 {
		t.Fatal("expected ordered pairs")
	}
	fsmtest.Check(t, spec, httpAdapter)
	fsmtest.Check(t, spec, httpAdapter, fsmtest.ConcurrentCommands())
	broken := func() fsmtest.Adapter {
		a := httpAdapter(t)
		send := a.Send
		blocked := false
		a.Send = func(id, event string) (bool, error) {
			if blocked {
				return false, nil
			}
			ok, err := send(id, event)
			blocked = !ok
			return ok, err
		}
		return a
	}
	if err := fsmtest.Replay(orderSpec(t, orderFixtures), broken); err != nil {
		t.Fatalf("single-command control: %v", err)
	}
	if err := fsmtest.Replay(spec, broken); err == nil || !strings.Contains(err.Error(), "accepted=false, want true") {
		t.Fatalf("latched refusal: %v", err)
	}
}

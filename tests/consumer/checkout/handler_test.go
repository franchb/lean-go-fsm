package checkout_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"example.org/fsm-consumer/checkout"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
)

type step struct {
	Source, Event, Target string
	Actions               []string
	Enabled               *bool
}

func readCases(t *testing.T, complete bool) [][]step {
	t.Helper()
	file, schema := "testdata/order.json", "lean-go-fsm/fixtures/v1"
	if complete {
		file, schema = "testdata/order-complete.json", "lean-go-fsm/fixtures/v2"
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Schema, Machine, Initial string
		Cases                    [][]step
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		t.Fatal(err)
	}
	if suite.Schema != schema || suite.Machine != "Order" ||
		suite.Initial != order.Initial().String() || len(suite.Cases) == 0 {
		t.Fatal("expected conformance cases for a new order")
	}
	for i, trace := range suite.Cases {
		for _, row := range trace {
			if (row.Enabled != nil) != complete {
				t.Fatalf("unexpected enabled field in %s, case %d", schema, i)
			}
		}
		if len(trace) == 0 {
			t.Fatalf("empty order case %d", i)
		}
	}
	return suite.Cases
}

func replayCase(steps []step, newHandler func(func(order.Action)) http.Handler) error {
	var delivered []string
	handler := newHandler(func(a order.Action) { delivered = append(delivered, a.String()) })
	for i, want := range steps {
		path := "/" + strings.ToLower(strings.TrimPrefix(want.Event, "Order.Event."))
		req := httptest.NewRequest(http.MethodPost, path, nil)
		res := httptest.NewRecorder()
		delivered = nil
		handler.ServeHTTP(res, req)
		status := http.StatusOK
		if want.Enabled != nil && !*want.Enabled {
			status = http.StatusConflict
		}
		if res.Code != status || !slices.Equal(delivered, want.Actions) {
			return fmt.Errorf("step %d from %s: POST %s returned %d and delivered %v, want %d and %v",
				i+1, want.Source, path, res.Code, delivered, status, want.Actions)
		}
		if status == http.StatusOK && res.Body.String() != want.Target {
			return fmt.Errorf("POST %s returned %q, want %q", path, res.Body.String(), want.Target)
		}
		state := httptest.NewRecorder()
		handler.ServeHTTP(state, httptest.NewRequest(http.MethodGet, "/state", nil))
		if state.Code != http.StatusOK || state.Body.String() != want.Target {
			return fmt.Errorf("state after %s was %q, want %q", path, state.Body.String(), want.Target)
		}
	}
	return nil
}

func TestOrderConformance(t *testing.T) {
	for _, tc := range []struct {
		schema   string
		complete bool
	}{{"v1", false}, {"v2", true}} {
		t.Run(tc.schema, func(t *testing.T) {
			for _, trace := range readCases(t, tc.complete) {
				last := trace[len(trace)-1]
				t.Run(last.Source+"/"+last.Event, func(t *testing.T) {
					if err := replayCase(trace, checkout.NewHandler); err != nil {
						t.Fatal(err)
					}
				})
			}
		})
	}
}

func TestFixturesDetectMisroutedPayment(t *testing.T) {
	brokenRoute := func(deliver func(order.Action)) http.Handler {
		handler := checkout.NewHandler(deliver)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/pay" {
				r.URL.Path = "/cancel"
			}
			handler.ServeHTTP(w, r)
		})
	}
	for _, trace := range readCases(t, false) {
		if trace[0].Event != "Order.Event.Pay" {
			continue
		}
		err := replayCase(trace, brokenRoute)
		if err == nil {
			t.Fatal("fixtures accepted a payment routed to cancellation")
		}
		t.Log(err)
		return
	}
	t.Fatal("missing payment trace")
}

func TestRefusedShippingCannotReturnOK(t *testing.T) {
	brokenStatus := func(deliver func(order.Action)) http.Handler {
		handler := checkout.NewHandler(deliver)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost && r.URL.Path == "/ship" {
				w.WriteHeader(http.StatusOK)
			}
			handler.ServeHTTP(w, r)
		})
	}
	for _, trace := range readCases(t, true) {
		last := trace[len(trace)-1]
		if last.Source == "Order.State.Created" && last.Event == "Order.Event.Ship" {
			if err := replayCase(trace, brokenStatus); err == nil {
				t.Fatal("accepted HTTP 200 on a refused shipment")
			} else {
				t.Log(err)
			}
			return
		}
	}
	t.Fatal("missing Created/Ship witness")
}

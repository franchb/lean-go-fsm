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
}

func readCases(t *testing.T) [][]step {
	t.Helper()
	data, err := os.ReadFile("testdata/order.json")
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
	if suite.Schema != "lean-go-fsm/fixtures/v1" || suite.Machine != "Order" ||
		suite.Initial != order.Initial().String() || len(suite.Cases) == 0 {
		t.Fatal("expected conformance cases for a new order")
	}
	for i, trace := range suite.Cases {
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
		if res.Code != http.StatusOK || res.Body.String() != want.Target || !slices.Equal(delivered, want.Actions) {
			return fmt.Errorf("step %d from %s: POST %s returned %d %q and delivered %v, want 200 %s and %v",
				i+1, want.Source, path, res.Code, res.Body.String(), delivered, want.Target, want.Actions)
		}
	}
	return nil
}

func TestOrderConformance(t *testing.T) {
	for _, trace := range readCases(t) {
		last := trace[len(trace)-1]
		t.Run(last.Source+"/"+last.Event, func(t *testing.T) {
			if err := replayCase(trace, checkout.NewHandler); err != nil {
				t.Fatal(err)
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
	for _, trace := range readCases(t) {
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

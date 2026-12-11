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

type fixtureSuite struct {
	file, version string
}

var (
	handled     = fixtureSuite{"testdata/order.json", "v1"}
	complete    = fixtureSuite{"testdata/order-complete.json", "v2"}
	twoCommands = fixtureSuite{"testdata/order-two-commands.json", "v3"}
)

func readCases(t *testing.T, fixture fixtureSuite) [][]step {
	t.Helper()
	schema := "lean-go-fsm/fixtures/" + fixture.version
	data, err := os.ReadFile(fixture.file)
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
			if (row.Enabled != nil) != (fixture != handled) {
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
	for _, fixture := range []fixtureSuite{handled, complete, twoCommands} {
		t.Run(fixture.version, func(t *testing.T) {
			traces := readCases(t, fixture)
			if fixture == twoCommands && len(traces) != 150 {
				t.Fatalf("got %d two-command cases, want 150", len(traces))
			}
			for _, trace := range traces {
				last := trace[len(trace)-1]
				name := last.Source + "/" + last.Event
				if fixture == twoCommands {
					if len(trace) < 2 {
						t.Fatal("missing the two tested commands")
					}
					first := trace[len(trace)-2]
					name = first.Source + "/" + first.Event + "/" + last.Event
				}
				t.Run(name, func(t *testing.T) {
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
	for _, trace := range readCases(t, handled) {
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
	for _, trace := range readCases(t, complete) {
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

type latchOnConflict struct {
	http.ResponseWriter
	refused *bool
}

func (w latchOnConflict) WriteHeader(code int) {
	if code == http.StatusConflict {
		*w.refused = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func TestTwoCommandsDetectLatchedRefusal(t *testing.T) {
	latched := func(deliver func(order.Action)) http.Handler {
		handler := checkout.NewHandler(deliver)
		refused := false
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if refused && r.Method == http.MethodPost {
				http.Error(w, "command unavailable", http.StatusConflict)
				return
			}
			handler.ServeHTTP(latchOnConflict{w, &refused}, r)
		})
	}
	for _, trace := range readCases(t, complete) {
		if err := replayCase(trace, latched); err != nil {
			t.Fatalf("the single-command suite exposed the mutation: %v", err)
		}
	}
	for _, trace := range readCases(t, twoCommands) {
		if len(trace) == 2 && trace[0].Source == "Order.State.Created" &&
			trace[0].Event == "Order.Event.Ship" && trace[1].Event == "Order.Event.Pay" {
			err := replayCase(trace, latched)
			const mismatch = "step 2 from Order.State.Created: POST /pay returned 409 and delivered [], want 200 and [Order.Action.Charge]"
			if err == nil || err.Error() != mismatch {
				t.Fatalf("latched refusal after shipping: got %v, want %s", err, mismatch)
			}
			t.Log(err)
			return
		}
	}
	t.Fatal("missing Created/Ship/Pay witness")
}

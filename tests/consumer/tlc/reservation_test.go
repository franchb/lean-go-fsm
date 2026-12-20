package tlc_test

import (
	_ "embed"
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest/tlc"
)

//go:embed testdata/reservation.json
var trace []byte

type request struct {
	id        string
	available bool
}

type observation struct {
	Receipt string `json:"receipt"`
	Result  string `json:"result"`
}

// The model supplies the operation ID and the current inventory reading.
// Only the receipt and the caller's reply are observable here.
func reserve(s tlc.Step) (request, observation, error) {
	var context struct {
		ID string `json:"id"`
	}
	var before struct {
		Available *bool `json:"available"`
	}
	var want observation
	if err := json.Unmarshal(s.Context, &context); err != nil {
		return request{}, want, err
	}
	if err := json.Unmarshal(s.Before, &before); err != nil {
		return request{}, want, err
	}
	if err := json.Unmarshal(s.After, &want); err != nil {
		return request{}, want, err
	}
	if context.ID == "" || before.Available == nil || want.Receipt == "" || want.Result == "" {
		return request{}, want, fmt.Errorf("incomplete reservation step")
	}
	return request{context.ID, *before.Available}, want, nil
}

type handler struct {
	broken bool
	saved  observation
	calls  []request
}

func (h *handler) send(req request) (observation, error) {
	h.calls = append(h.calls, req)
	result := "SoldOut"
	if req.available {
		result = "Reserved"
	}
	if h.saved.Receipt != req.id {
		h.saved = observation{req.id, result}
	}
	if h.broken {
		// Keep the stored decision, but recompute the reply on retry.
		return observation{h.saved.Receipt, result}, nil
	}
	return h.saved, nil
}

func TestReservation(t *testing.T) {
	rules := map[string]tlc.Rule[request, observation]{
		"Reserve": {Map: reserve},
		"Restock": {Ignore: true},
		"Retry":   {Map: reserve},
	}
	for _, broken := range []bool{false, true} {
		h := handler{broken: broken}
		err := tlc.Replay(trace, rules, h.send)
		calls := h.calls
		if len(calls) != 2 || calls[0] != (request{"request-a", false}) || calls[1] != (request{"request-a", true}) {
			t.Fatalf("unexpected calls %v, replay error %v", calls, err)
		}
		if !broken {
			if err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), "step 3 (Retry, state 3 -> 4) at Reservation:18:14") ||
			!strings.Contains(err.Error(), "Result:Reserved") || !strings.Contains(err.Error(), "Result:SoldOut") {
			t.Fatalf("expected wrong reply at original Retry step, got %v", err)
		}
	}
}

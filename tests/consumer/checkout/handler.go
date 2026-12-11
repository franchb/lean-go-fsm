// Package checkout serves the commands for one order.
package checkout

import (
	"fmt"
	"net/http"
	"sync"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
)

// NewHandler starts a new order and sends its actions to deliver in emission order.
func NewHandler(deliver func(order.Action)) http.Handler {
	mux := http.NewServeMux()
	state := order.Initial()
	var mu sync.Mutex
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprint(w, state)
	})
	for pattern, event := range map[string]order.Event{
		"POST /pay":     order.EventPay(),
		"POST /cancel":  order.EventCancel(),
		"POST /ship":    order.EventShip(),
		"POST /deliver": order.EventDeliver(),
		"POST /refund":  order.EventRefund(),
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			if !order.Enabled(state, event) {
				http.Error(w, "command unavailable", http.StatusConflict)
				return
			}
			next, actions := order.Step(state, event)
			state = next
			for _, action := range actions {
				deliver(action)
			}
			fmt.Fprint(w, state)
		})
	}
	return mux
}

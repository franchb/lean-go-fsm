// Command cmd writes the checkout declaration for import-go.
package main

import (
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	chart := gotable.Chart[string, string, string]{
		Name: "Checkout", Initial: "initializing",
		Events: []string{"addressVerified", "paymentVerified"},
		Actions: []string{"openCheckout", "beginValidation", "checkAddress", "checkPayment",
			"recordPayment", "markValidated", "closeValidation", "approveOrder", "notifyReady"},
		Nodes: []gotable.Node[string, string]{
			{ID: "initializing", Entry: []string{"openCheckout"}},
			{ID: "validating", Initial: "checkingAddress", Entry: []string{"beginValidation"}, Exit: []string{"closeValidation"}},
			{ID: "checkingAddress", Parent: "validating", Entry: []string{"checkAddress"}},
			{ID: "checkingPayment", Parent: "validating", Entry: []string{"checkPayment"}},
			{ID: "validationDone", Parent: "validating", Entry: []string{"markValidated"}},
			{ID: "approved"},
			{ID: "readyToCharge", Entry: []string{"notifyReady"}},
		},
		Handlers: []gotable.Handler[string, string, string]{
			{Source: "checkingAddress", Event: "addressVerified", Target: "checkingPayment"},
			{Source: "checkingPayment", Event: "paymentVerified", Target: "validationDone", Actions: []string{"recordPayment"}},
		},
		Final: []string{"validationDone"},
		Done: []gotable.Automatic[string, string]{
			{Source: "validating", Target: "approved", Actions: []string{"approveOrder"}},
		},
		Always: []gotable.Automatic[string, string]{
			{Source: "initializing", Target: "validating"},
			{Source: "approved", Target: "readyToCharge"},
		},
		Executor: &gotable.Executor[string]{Phases: []gotable.ActionPhase[string]{
			{Action: "openCheckout", Phase: gotable.Transactional},
			{Action: "beginValidation", Phase: gotable.Transactional},
			{Action: "checkAddress", Phase: gotable.AfterCommit},
			{Action: "checkPayment", Phase: gotable.AfterCommit},
			{Action: "recordPayment", Phase: gotable.Transactional},
			{Action: "markValidated", Phase: gotable.Transactional},
			{Action: "closeValidation", Phase: gotable.Transactional},
			{Action: "approveOrder", Phase: gotable.AfterCommit},
			{Action: "notifyReady", Phase: gotable.AfterCommit},
		}},
	}
	table, err := chart.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}

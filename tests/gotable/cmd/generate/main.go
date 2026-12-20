// Command generate creates a Lean proof project and a checked Go package.
package main

import (
	"context"
	"log"

	"example.org/kiosk"
)

func main() {
	if _, err := kiosk.WithInspection().GenerateUpgrade(context.Background(), kiosk.Cancellation, "cancellation-model", "cancellation"); err != nil {
		log.Fatal(err)
	}
	if _, err := kiosk.Candidate(false).GenerateUpgrade(context.Background(), kiosk.Order, "upgrade", "revised"); err != nil {
		log.Fatal(err)
	}
	if err := kiosk.Transfer.Generate(context.Background(), "transfer-model", "transfer"); err != nil {
		log.Fatal(err)
	}
	if err := kiosk.Order.Generate(context.Background(), "checkout-model", "checkout"); err != nil {
		log.Fatal(err)
	}
	if err := kiosk.Kiosk.Generate(context.Background(), "model", "machine"); err != nil {
		log.Fatal(err)
	}
}

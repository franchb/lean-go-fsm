// Command generate creates a Lean proof project and a checked Go package.
package main

import (
	"context"
	"log"

	"example.org/kiosk"
)

func main() {
	if err := kiosk.Kiosk.Generate(context.Background(), "model", "machine"); err != nil {
		log.Fatal(err)
	}
}

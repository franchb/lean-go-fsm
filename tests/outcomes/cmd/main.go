package main

import (
	"context"
	"log"

	"example.org/reservation"
)

func main() {
	spec := reservation.Table()
	effective, err := spec.GenerateUpgrade(context.Background(), reservation.Original, "model", "machine")
	if err != nil {
		log.Fatal(err)
	}
	if len(effective.Outcomes) != len(spec.Rows) {
		log.Fatal("upgrade dropped outcomes")
	}
}

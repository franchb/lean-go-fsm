package main

import (
	"bytes"
	"context"
	"log"
	"os"

	"example.org/reservation"
)

func main() {
	spec := reservation.Table()
	if len(os.Args) > 1 {
		if os.Args[1] == "fulfill" {
			spec = reservation.Fulfillment
		}
		if os.Args[1] == "old" {
			spec = reservation.Original
		}
		if err := spec.Write(os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := reservation.Fulfillment.Generate(context.Background(), "fulfillment-model", "fulfillment"); err != nil {
		log.Fatal(err)
	}
	effective, err := spec.GenerateUpgrade(context.Background(), reservation.Original, "model", "machine")
	if err != nil {
		log.Fatal(err)
	}
	var doc bytes.Buffer
	if err = effective.Write(&doc); err != nil {
		log.Fatal(err)
	}
	if err = os.WriteFile("effective.json", doc.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
	var suite bytes.Buffer
	if err = effective.WriteMonitorFixtures(&suite); err != nil {
		log.Fatal(err)
	}
	if err = os.WriteFile("monitor.json", suite.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
	if len(effective.Outcomes) != len(spec.Rows) {
		log.Fatal("upgrade dropped outcomes")
	}
}

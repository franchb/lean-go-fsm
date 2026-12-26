package main

import (
	"bytes"
	"context"
	"io"
	"log"
	"os"

	"example.org/reservation"
)

func save(path string, write func(io.Writer) error) {
	var output bytes.Buffer
	if err := write(&output); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(path, output.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}
func main() {
	spec := reservation.Executable()
	if len(os.Args) > 1 {
		if os.Args[1] == "extended" {
			spec = reservation.Extended()
		}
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
	if _, err := reservation.Extended().GenerateUpgrade(context.Background(), reservation.Original, "extended-model", "extended"); err != nil {
		log.Fatal(err)
	}
	if err := reservation.Fulfillment.Generate(context.Background(), "fulfillment-model", "fulfillment"); err != nil {
		log.Fatal(err)
	}
	effective, err := spec.GenerateUpgrade(context.Background(), reservation.Original, "model", "machine")
	if err != nil {
		log.Fatal(err)
	}
	save("effective.json", effective.Write)
	save("monitor.json", effective.WriteMonitorFixtures)
	if len(effective.Outcomes) != len(spec.Rows) {
		log.Fatal("upgrade dropped outcomes")
	}
}

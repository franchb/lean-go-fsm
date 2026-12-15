package main

import (
	"example.org/kiosk"
	"log"
	"os"
)

func main() {
	chart := kiosk.Transfer
	table, err := chart.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}

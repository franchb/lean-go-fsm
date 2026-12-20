package main

import (
	"bytes"
	"context"
	"log"
	"os"

	p "example.org/policy"
	"github.com/franchb/lean-go-fsm/gotable"
)

func generate[E, A ~string](name string, build func() (gotable.Table[string, E, A], error)) {
	if len(os.Args) > 1 && os.Args[1] != name {
		return
	}
	table, err := build()
	if err != nil {
		log.Fatal(err)
	}
	if len(os.Args) > 1 {
		err = table.Write(os.Stdout)
	} else {
		err = table.Generate(context.Background(), name+"-model", name)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	generate("link", p.Link.Flatten)
	generate("parts", p.Parts.Table)
	generate("jobs", p.Jobs.Table)
	generate("attempts", p.Attempts.Table)
	generate("sensor", p.Sensor.Table)
	if len(os.Args) > 1 {
		if os.Args[1] == "export" {
			if err := p.Orders.Write(os.Stdout); err != nil {
				log.Fatal(err)
			}
		}
		return
	}
	var src bytes.Buffer
	if err := p.Orders.WriteMonitor(&src, "audit"); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll("audit", 0755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("audit/monitor.go", src.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
	if err := p.Orders.Generate(context.Background(), "order-model", "orders"); err != nil {
		log.Fatal(err)
	}
}

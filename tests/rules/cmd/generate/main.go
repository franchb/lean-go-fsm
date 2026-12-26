package main

import (
	"bytes"
	"context"
	"io"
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
	generate("barrier", p.BarrierTable)
	generate("timed", p.TimedHandshake)
	generate("shared", p.Shared.Flatten)
	generate("upload", p.Upload.Flatten)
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
	if err := upgradeParts(); err != nil {
		log.Fatal(err)
	}
	companion("named", "parts", p.Parts.WriteNamed)
	companion("trace", "upload", p.Upload.WriteGuardTrace)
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
	var cases bytes.Buffer
	if err := p.Orders.WriteMonitorFixtures(&cases); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("monitor-cases.json", cases.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}

func upgradeParts() error {
	old, err := p.Parts.Table()
	if err != nil {
		return err
	}
	alternate, err := p.Parts.InFieldOrder("attempt", "part")
	if err != nil {
		return err
	}
	alternate.Inputs = append(alternate.Inputs, p.Command{Kind: "retry", Values: []p.PartNumber{1, 1}})
	aligned, err := alternate.InFieldOrder(old.Tuples.Fields...)
	if err != nil {
		return err
	}
	next, err := aligned.Table()
	if err != nil {
		return err
	}
	_, err = next.GenerateUpgrade(context.Background(), old, "parts-upgrade", "revisedparts")
	return err
}

func companion(pkg, machine string, write func(io.Writer, string, string) error) {
	var buf bytes.Buffer
	if err := write(&buf, pkg, "example.org/policy/"+machine); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(pkg, 0755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(pkg+"/"+machine+".go", buf.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}

package main

import (
	"bytes"
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

type point = gotable.Tuple[string, uint16]
type rule = gotable.TupleRule[string, string, string, uint16]
type set = gotable.Assignment[uint16]

func main() {
	anyPair := []gotable.Compare{gotable.Any, gotable.Any}
	chart := gotable.TupleChart[string, string, string, uint16]{
		Name: "Upload", Fields: []string{"part", "attempt"},
		Initial: point{Kind: "active", Values: []uint16{1, 1}},
		Configs: []point{
			{Kind: "active", Values: []uint16{1, 1}},
			{Kind: "active", Values: []uint16{1, 3}},
			{Kind: "active", Values: []uint16{2, 1}},
		},
		Inputs: []point{
			{Kind: "queue", Values: []uint16{1, 2}},
			{Kind: "queue", Values: []uint16{2, 1}},
			{Kind: "advance", Values: []uint16{2, 1}},
			{Kind: "ignore", Values: []uint16{1, 2}},
		},
		Actions: []string{"record", "notify", "audit", "archive"},
		Bindings: []gotable.TupleBinding[string]{
			{Action: "record", Phase: gotable.Transactional, Source: gotable.CaptureBefore},
			{Action: "notify", Phase: gotable.AfterCommit, Source: gotable.CaptureInput},
			{Action: "audit", Phase: gotable.AfterCommit, Source: gotable.CaptureBefore},
			{Action: "archive", Phase: gotable.AfterCommit, Source: gotable.CaptureAfter},
		},
		Rows: []rule{
			{Source: "active", Event: "queue", When: anyPair, Target: "active",
				Set:     []set{{Op: gotable.SetValue, Value: 1}, {Op: gotable.SetValue, Value: 3}},
				Actions: []string{"record", "notify", "notify", "audit", "archive"}},
			{Source: "active", Event: "advance", When: anyPair, Target: "active",
				Set: []set{{Op: gotable.StorePayload}, {Op: gotable.StorePayload}}},
			{Source: "active", Event: "ignore", When: anyPair, Refuse: true},
		},
	}
	table, err := chart.Table()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
	var src bytes.Buffer
	if err := chart.WriteNamed(&src, "upload", "example.org/typedexecutor/machine"); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll("upload", 0755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("upload/upload.go", src.Bytes(), 0644); err != nil {
		log.Fatal(err)
	}
}

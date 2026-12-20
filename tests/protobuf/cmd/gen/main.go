// Command gen pins checkout's Protobuf names and numbers to fixture symbols.
package main

import (
	"log"
	"os"

	"example.org/orderwire/wire"
	"github.com/franchb/lean-go-fsm/fsmtest/protoenum"
)

func main() {
	src, err := protoenum.Generate[wire.Event]("checkout", wire.Event_value, []protoenum.Value{
		{Name: "EVENT_UNSPECIFIED", Number: 0, Unspecified: true},
		{Name: "EVENT_PAY", Number: 1, Symbol: "Order.Event.Pay"},
		{Name: "EVENT_CHARGE", Number: 1, Symbol: "Order.Event.Pay"},
		{Name: "EVENT_SHIP", Number: 2, Symbol: "Order.Event.Ship"},
		{Name: "EVENT_DELIVER", Number: 3, Symbol: "Order.Event.Deliver"},
		{Name: "EVENT_CANCEL", Number: 4, Symbol: "Order.Event.Cancel"},
		{Name: "EVENT_REFUND", Number: 5, Symbol: "Order.Event.Refund"},
	})
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("mapping.go", src, 0644); err != nil {
		log.Fatal(err)
	}
}

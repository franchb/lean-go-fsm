package main

import (
	"context"
	p "example.org/policy"
	"log"
	"os"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "export" {
		if err := p.Orders.Write(os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := p.Orders.Generate(context.Background(), "order-model", "orders"); err != nil {
		log.Fatal(err)
	}
}

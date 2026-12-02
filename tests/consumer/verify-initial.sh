#!/usr/bin/env bash
# Verify the generator from a Go project with no dependency on the source checkout.
set -euo pipefail
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm
cp -R examples/order/{source,proof,proof-contract.json} "$work/"
# The existing order theorems still apply to this reordered, observably identical model.
sed -i 's/states \[Created, Paid/states [Paid, Created/; /Created on Pay/i\    Created on Ship => Created emits [],' "$work/source/Order.lean"
cd "$work"
go mod init example.org/orders
./lean-go-fsm gen source/Order.lean -o machine
cat > consumer_test.go <<'GO'
package orders_test

import (
	"testing"
	order "example.org/orders/machine"
)

func TestDeclaredInitialAndExplicitHandler(t *testing.T) {
	var zero order.State
	if zero == order.Initial() || !order.Initial().IsCreated() {
		t.Fatalf("initial %v, zero %v", order.Initial(), zero)
	}
	if !order.Enabled(order.Initial(), order.EventShip()) || order.Enabled(order.Initial(), order.EventDeliver()) {
		t.Fatal("explicit no-op and default stay have different availability")
	}
}
GO
go test ./...

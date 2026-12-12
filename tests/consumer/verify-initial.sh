#!/usr/bin/env bash
# Generate and exercise an independent Go machine, then bind the durable order adapter to it.
set -euo pipefail
repo=$PWD
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go build -o "$work/lean-go-fsm" ./cmd/lean-go-fsm
cp -R examples/order/{source,proof,proof-contract.json} "$work/"
# The existing order theorems still apply after reordering the states and enabling silent Ship.
sed -i 's/states \[Created, Paid/states [Paid, Created/; /Created on Pay/i\    Created on Ship => Created emits [],' "$work/source/Order.lean"
cat >> "$work/source/Order.lean" <<'LEAN'
namespace Order
structure Data where
  part : UInt32
  attempt : UInt64
inductive Input where
  | Ship (part : UInt32)
  | Deliver
def enabledInput (s : State) (d : Data) (i : Input) : Bool :=
  enabled s (match i with | .Ship part => if d.part = part then .Ship else .Deliver | .Deliver => .Deliver)
inductive Effect where
  | Notify (action : Action) (part : UInt32)
  | Silent
def startResult : Result := ⟨initialState, .cons .Confirm (.cons .Dispatch .nil)⟩
def bindInitialEffect (_ : State) (data : Data) (action : Action) : Effect := .Notify action data.part
end Order
LEAN
jq '.roots += ["Order.enabledInput", "Order.startResult", "Order.bindInitialEffect"]' "$work/proof-contract.json" > "$work/typed.json"
mv "$work/typed.json" "$work/proof-contract.json"
cd "$work"
go mod init example.org/orders
./lean-go-fsm gen source/Order.lean -o machine
./lean-go-fsm export source/Order.lean > table.json
jq -e '
  .schema == "lean-go-fsm/table/v1" and
  .initial == "Order.State.Created" and .states[0] == "Order.State.Paid" and
  ([.transitions[] | select(.source == .target and .source == "Order.State.Created" and .event == "Order.Event.Ship" and .actions == [])] | length == 1) and
  ([.transitions[] | select(.source == "Order.State.Created" and .event == "Order.Event.Deliver")] | length == 0)
' table.json >/dev/null
./lean-go-fsm graph table.json > table.dot
grep -Fqx '  "Order.State.Created" -> "Order.State.Created" [label="Ship"];' table.dot
if grep -F '"Order.State.Created" ->' table.dot | grep -Fq '[label="Deliver'; then
  echo "implicit default rendered as a handled transition" >&2
  exit 1
fi
cat > consumer_test.go <<'GO'
package orders_test

import (
	"testing"
	"encoding/json"
	"slices"
	order "example.org/orders/machine"
)

func TestStartupEffectArguments(t *testing.T) {
	state, effects := order.StartEffects(order.Data{Part: 42})
	want := []order.Effect{order.EffectNotify(order.ActionConfirm(), 42), order.EffectNotify(order.ActionDispatch(), 42)}
	if state != order.Initial() || !slices.Equal(effects, want) {
		t.Fatalf("StartEffects = %v, %v", state, effects)
	}
}

func TestDeclaredInitialAndExplicitHandler(t *testing.T) {
	var zero order.State
	if zero == order.Initial() || !order.Initial().IsCreated() {
		t.Fatalf("initial %v, zero %v", order.Initial(), zero)
	}
	initial := order.Initial()
	b, err := json.Marshal(initial)
	if err != nil { t.Fatal(err) }
	var restored order.State
	if err := json.Unmarshal(b, &restored); err != nil { t.Fatal(err) }
	for _, state := range []order.State{initial, restored} {
		if !order.InState(state, order.NodeCreated()) || order.InState(state, order.NodePaid()) {
			t.Fatal("flat membership must identify the active state")
		}
		if got, want := order.EnabledEvents(state), []order.Event{order.EventPay(), order.EventShip(), order.EventCancel()}; !slices.Equal(got, want) {
			t.Fatalf("EnabledEvents(%v) = %v, want %v", state, got, want)
		}
		data := order.Data{Part: 42}
		if !order.EnabledInput(state, data, order.InputShip(42)) || order.EnabledInput(state, data, order.InputShip(41)) {
			t.Fatal("typed query must distinguish an explicitly handled no-op from default stay")
		}
	}
	if !order.Enabled(order.Initial(), order.EventShip()) || order.Enabled(order.Initial(), order.EventDeliver()) {
		t.Fatal("explicit no-op and default stay have different availability")
	}
}
GO
go test ./...

# Give the fixture exporter an explicit no-op, an implicit default, and a
# declared handler that no event sequence from the initial state can reach.
sed -i 's/states \[Paid, Created/states [Unreachable, Paid, Created/; /Created on Pay/i\    Unreachable on Pay => Paid emits [Charge],' source/Order.lean
./lean-go-fsm fixtures source/Order.lean > fixtures.json
jq -e '
  .initial == "Order.State.Created" and
  ([.cases[][-1] | select(.source == "Order.State.Created" and .event == "Order.Event.Ship" and .target == .source and .actions == [])] | length == 1) and
  all(.cases[][]; .source != "Order.State.Unreachable" and (.source != "Order.State.Created" or .event != "Order.Event.Deliver"))
' fixtures.json >/dev/null

# Exercise the stock durable adapter against the generated silent Ship transition.
module=github.com/franchb/lean-go-fsm
go mod edit -replace="$module=$repo"
mkdir durable
for file in "$repo"/examples/order/durable/*.go; do
  [[ "$file" == *_test.go ]] && continue
  sed "s|$module/examples/order/machine|example.org/orders/machine|" "$file" > "durable/${file##*/}"
done
cp "$repo/tests/consumer/testdata/silentorder/receipt_test.go" .
go test -mod=mod -count=1 -run '^TestSilentCommandReceipt$' .

# Map Protobuf enums to fixture symbols

Use [protoenum](../fsmtest/protoenum) in a Go generator that imports your
Protobuf bindings. The [checkout example](../tests/protobuf/cmd/gen/main.go)
generates an adapter in a separate package. Only the consumer module needs
the Protobuf runtime. The conformance SDK and generator use the Go standard
library.

## Pin the wire contract

After regenerating the Go bindings, pass the enum type and its complete
name-to-number table. Use `Event_value` from the same build as `wire.Event`.
The reverse table drops aliases. A filtered or stale table can hide additions.

```go
src, err := protoenum.Generate[wire.Event]("checkout", wire.Event_value, []protoenum.Value{
    {Name: "EVENT_UNSPECIFIED", Number: 0, Unspecified: true},
    {Name: "EVENT_PAY", Number: 1, Symbol: "Order.Event.Pay"},
    {Name: "EVENT_CHARGE", Number: 1, Symbol: "Order.Event.Pay"},
})
```

This example covers an enum with three names. List every name in your
schema, including aliases. Keep the expected numbers as literals so a
renumbering requires review. Write `src` only on success. The generator
rejects missing, stale or repeated names, changed numbers, aliases with
different meanings and symbols that could encode to more than one number.

## Use the generated adapter

- `EventFromSymbol("Order.Event.Pay")` returns wire number 1. An unknown
  symbol returns an error wrapping `ErrEventSymbol`. Check it before sending.
- `EventToSymbol` maps both payment names to the same symbol. The wire
  carries the number, so the original spelling cannot be recovered.
- `errors.Is(err, ErrEventUnspecified)` identifies a declared sentinel.
  Give zero a symbol instead when it represents a real event. For fields
  with presence, check absence before reading a defaulted value.
- `errors.Is(err, ErrEventNumber)` identifies an unknown number. The
  [example schema](../tests/protobuf/wire/order.proto) uses an open proto3
  enum. A decoder that discards unknown numbers or substitutes a default
  loses that distinction before the adapter runs.

The [consumer tests](../tests/protobuf/mapping_test.go) marshal and unmarshal
requests, round-trip every mapped value and replay the complete order fixture.
An independent dispatch table routes payments to cancellation in the broken
handler. Replay catches the incorrect state and action even though the enum
round trips pass. The Go checks depend on the declared symbols and the
decoder. The Lean order contract covers the model, with serialization and
routing outside its scope.

## Reproduce the checks

```sh
go test -race -count=1 ./fsmtest/protoenum
bash tests/protobuf/verify.sh
```

The script regenerates both files in a temporary module, compares them with
the tracked files and adds a new number and a new alias in separate schema
changes. Both must fail generation. It uses protoc 36.2 (downloaded with a
pinned checksum if needed on Linux x86-64) and the consumer's pinned
`protoc-gen-go`. To update the example after reviewing a schema change,
install protoc 36.2 and run these commands from the repository root.

```sh
cd tests/protobuf
tools=$(mktemp -d)
go build -o "$tools/protoc-gen-go" google.golang.org/protobuf/cmd/protoc-gen-go
PATH="$tools:$PATH" protoc --go_out=. --go_opt=paths=source_relative wire/order.proto
go run ./cmd/gen
go test -race -count=1 ./...
```

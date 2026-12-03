# Ragel vs lean-go-fsm for Go applications

Both tools generate Go. Choose based on the question your state machine has to answer. An upload service, for example, has two decisions to make when an acknowledgement arrives.

## Is this a complete message?

Suppose the wire format sends `ACK 42 11` followed by a newline. This Ragel rule recognizes an acknowledgement with two decimal fields.

```ragel
ack = 'ACK ' [0-9]+ ' ' [0-9]+ '\n';
```

Ragel compiles the expression into a deterministic state machine. You can attach Go actions to collect the two fields and retain the parser state when a read ends halfway through a message. Ragel also supports explicit state charts and integer event alphabets. To feed this parser's output to the upload model, reject values that don't fit the part's `uint32` or the attempt's `uint64` before constructing `InputAck`. [Ragel 6.10 user guide](https://www.colm.net/files/ragel/ragel-guide-6.10.pdf) · [Go input types](../examples/upload/machine/step.go)

## Should this acknowledgement commit a part?

The upload example accepts a typed `InputAck(part, attempt)`. Suppose part 42 timed out on attempt 10 and the service is now waiting on attempt 11. The delayed acknowledgement for attempt 10 is well formed. Acting on it would commit the wrong attempt.

A Go action on a Ragel transition can check both IDs. In lean-go-fsm the team can also state the rule separately in `wrongAck`. For **every** control state, data value, and acknowledgement, a mismatched ID leaves the state and data unchanged and emits no actions. Generation rechecks the proof, `wrong_ack_ignored`, against the current model. The Go service calls `StepInput(state, data, input)` and receives the next state, updated data, and ordered actions. [Upload contract](../examples/upload/proof/UploadContract.lean) · [Proofs](../examples/upload/proof/UploadProofs.lean) · [Go usage](../examples/upload/README.md)

## What does a proof buy the Go team?

Consider a change that lets a newly created order go straight to `Shipped`. Lean rejects the existing proof because that one-event path never visits `Paid`. A second rule requires an earlier `Charge` for every emitted `Refund`. Both cover the full history from `Initial()`. If you resume an order, the service must restore the state reached by that history. Whether a payment processor accepted a charge is a separate event the service would have to model. Review changes to the contract as changes to the requirements. [Order transitions](../examples/order/source/Order.lean) · [Contract](../examples/order/proof/OrderContract.lean) · [Proofs](../examples/order/proof/OrderProofs.lean)

Generation checks the Lean theorems and validates that whenever the intermediate program returns, its result agrees with Lean. The Go emitter, generated API, and Go compiler are trusted. This repository's CI compares Go with Lean for every state/event pair in the order and connection examples and for recorded and fuzzed upload traces. For your own machine, you supply that comparison. The service owns event serialization, durable writes, retries, and delivery of external effects. [Verification details](../README.md#what-is-and-is-not-guaranteed) · [SQLite recovery example](../examples/upload/durable/README.md)

## Is it worth adopting?

Consumers need Go and its standard library. Regenerating uses Go 1.27.4, Lean/Lake 4.36.0, and the pinned alpha extractor `v0.1.0-alpha.19`. The library can decide four common properties automatically, including action ordering. A custom rule may need someone who can write and maintain a Lean proof. For example, `paidInPast` uses induction over the event sequence. For a small machine with straightforward transitions, a Go switch and table-driven tests can be cheaper to maintain. [Generation requirements](../README.md#generate-and-verify) · [Order proofs](../examples/order/proof/OrderProofs.lean)

To pilot lean-go-fsm alongside a deployed Ragel workflow, pick one costly failure, such as committing a stale acknowledgement. Generate event sequences in a Go test. If Ragel reads bytes, encode the events for Ragel and give the model their typed equivalents. Have the Ragel handlers record intended effects in a test slice. After each event, compare the ordered effects and any application-visible phase. This gives regression coverage for the Ragel implementation on the sequences you exercise. If throughput matters, benchmark the same operation on both implementations before switching.

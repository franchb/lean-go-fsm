# Ragel vs lean-go-fsm for Go applications

Both tools generate Go. Choose based on the question your state machine has to answer. An upload service, for example, has two decisions to make when an acknowledgement arrives.

## Is this a complete message?

Suppose the wire format sends `ACK 42 11` followed by a newline. This Ragel rule recognizes an acknowledgement with two decimal fields.

```ragel
ack = 'ACK ' [0-9]+ ' ' [0-9]+ '\n';
```

Ragel compiles the expression into a deterministic state machine. You can attach Go actions to collect the two fields and retain the parser state when a read ends halfway through a message. Ragel also supports explicit state charts and integer event alphabets. If the existing parser already handles framing and decoding, keep it. [Ragel user guide, chapters 2, 4, and 5](https://www.colm.net/files/ragel/ragel-guide-6.10.pdf)

## Should this acknowledgement commit a part?

The upload example accepts a typed `InputAck(part, attempt)`. Suppose part 42 timed out on attempt 10 and the service is now waiting on attempt 11. The delayed acknowledgement for attempt 10 is well formed. Acting on it would commit the wrong attempt.

The Lean contract states that for **every** control state, data value, and acknowledgement, a mismatched part or attempt leaves the state and data unchanged and emits no actions. You can read that rule in `wrongAck` and its proof in `wrong_ack_ignored`. The Go application calls `StepInput(state, data, input)` and receives the next state, updated data, and ordered actions. A Ragel parser can supply those typed events directly. [Upload contract](../examples/upload/proof/UploadContract.lean) · [Proofs](../examples/upload/proof/UploadProofs.lean) · [Go usage](../examples/upload/README.md)

## What does a proof buy the Go team?

Consider a change that lets a newly created order go straight to `Shipped`. Lean rejects the existing proof because that one-event path never visits `Paid`. The same contract requires an earlier `Charge` for every emitted `Refund`. A reviewer can inspect those business rules independently of the transition table. They describe the model's action order. Whether a payment processor actually accepted a charge is a separate event the service would have to model. [Order transitions](../examples/order/source/Order.lean) · [Contract](../examples/order/proof/OrderContract.lean) · [Proofs](../examples/order/proof/OrderProofs.lean)

Generation checks the Lean theorems and validates that whenever the intermediate program returns, its result agrees with Lean. The Go emitter, generated API, and Go compiler are trusted parts of the path. CI compares Go results with an independently evaluated Lean model. The application still owns event serialization, durable writes, retries, and delivery of external effects. [Verification details](../README.md#what-is-and-is-not-guaranteed) · [SQLite recovery example](../examples/upload/durable/README.md)

## Is it worth adopting?

Running the generated package needs Go and its standard library. Changing the machine requires the pinned Lean/Lake toolchain and the Go generator. The team also takes ownership of the proof statements and updates affected proofs when requirements change. For a small machine with straightforward transitions, a Go switch and table-driven tests can be cheaper to maintain. [Generation requirements](../README.md#generate-and-verify)

For an existing Ragel implementation, try one rule whose violation would matter in production. Feed the same event sequences to the existing machine and the extracted model in a Go test. Compare the observable state and emitted actions after each event. This lets you keep the deployed implementation and measure the cost of maintaining the model. Agreement on the tested sequences gives regression coverage. If throughput matters, benchmark both on the same workload before switching.

# Deliver an outbox action to a workflow

`workflowmsg` uses one shared SQLite database. Use a unique immutable instance ID for each workflow run. Call `Install` and `Register` before routing messages and `Retire` when a receiver ends.

1. In the sender's immediate transaction, call `Send` after `sqliteoutbox.Queue.Enqueue`. Supply the action ID, receiver run and an optional earlier message ID for that receiver. Send captures the original kind and payload. Each action routes to one receiver.
2. The delivery handler calls `Admit` with that action ID in a new transaction. Commit before acknowledging delivery. Repeated admission preserves the receiver receipt.
3. Call `Consume` in an immediate transaction. Save the receiver's state and intents using the supplied transaction and propagate every error. Check `Applied` to recover a lost reply. Retain the message rows for the retry window and any dependent messages.

Independent messages can proceed while a predecessor is outstanding. The dependency represents one causal edge. A worker crash can repeat a callback whose transaction rolled back. Keep external calls outside the callback.

The [Lean contract](../examples/deploy/proof/WorkflowMessages.lean) checks readiness and duplicate suppression for the modeled receiver. The [consumer test](../tests/consumer/workflow_messages_test.go) dispatches generated deployment events after out-of-order admission and restart.

## Check a typed link before creating effects

Declare the output and input independently as `Port[Parcel]` values. Set Schema to the same versioned name and After to a map such as `map[string]string{"pack":"", "ship":"pack"}`. Connect checks every output kind, its prerequisite and the absence of dependency cycles. Receivers may support additional independent kinds. Use deterministic JSON payloads.

Create effects with `link.Effect`, enqueue and call `link.Route` in the sender transaction. It checks the stored payload and predecessor for that receiver. Deliver IDs with Admit and call `link.Consume` inside the receiver transaction. The typed receiver rechecks the schema and prerequisite on the persisted message. Applications own business checks on the payload, including order identity.

The [Lean contract](../examples/checkout/proof/Ports.lean) relates the two local message traces for packing and shipping. Each accepted send satisfies the receiver declaration, application requires an earlier send, and a receiver/key pair is applied at most once. The [Go test](../tests/consumer/ports_test.go) compares the separate order and fulfillment traces after early delivery, a restart and redelivery.

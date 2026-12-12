# Deliver an outbox action to a workflow

`workflowmsg` uses one shared SQLite database. Use a unique immutable instance ID for each workflow run. Call `Install` and `Register` before routing messages and `Retire` when a receiver ends.

1. In the sender's immediate transaction, call `Send` after `sqliteoutbox.Queue.Enqueue`. Supply the action ID, receiver run and an optional earlier message ID for that receiver. Send captures the original kind and payload. Each action routes to one receiver.
2. The delivery handler calls `Admit` with that action ID in a new transaction. Commit before acknowledging delivery. Repeated admission preserves the receiver receipt.
3. Call `Consume` in an immediate transaction. Save the receiver's state and intents using the supplied transaction and propagate every error. Check `Applied` to recover a lost reply. Retain the message rows for the retry window and any dependent messages.

Independent messages can proceed while a predecessor is outstanding. The dependency represents one causal edge. A worker crash can repeat a callback whose transaction rolled back. Keep external calls outside the callback.

The [Lean contract](../examples/deploy/proof/WorkflowMessages.lean) checks readiness and duplicate suppression for the modeled receiver. The [consumer test](../tests/consumer/workflow_messages_test.go) dispatches generated deployment events after out-of-order admission and restart.

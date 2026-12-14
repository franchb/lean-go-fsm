# Restartable checkout service

Run the HTTP server and its worker with Go 1.27.4 and cgo. The demo binds to loopback, has no authentication, and uses a separate SQLite ledger to simulate an idempotent processor. It never takes payment details. Use a fresh directory or dedicated database paths. PostgreSQL replaces the workflow store only.

```sh
go run ./cmd/checkout -db /tmp/orders.db -processor /tmp/processor.db -fail-shipping
```

For PostgreSQL set `CHECKOUT_POSTGRES_DSN` to a database with a dedicated schema. Startup installs the workflow tables and runs the additive receipt migrations. Keep the same processor file across restarts. The application accepts checkout/v1 data only. Back up the workflow database and processor together before upgrading. Test restored copies and pending commands against the candidate, and keep older schema readers until the relevant receipts expire.

## Exercise one order

```sh
base=http://127.0.0.1:8080
curl -i -X POST "$base/orders/cart"
curl -i -X POST "$base/orders/cart/pay/p"
curl "$base/orders/cart/receipts/p"
curl "$base/orders/cart"
```

HTTP 202 means durable admission. Poll the receipt until HTTP 200 and inspect Accepted and Reply. The receipt records the command's original response. The order endpoint shows live progress. Wait for Phase to reach ready, then run the shipping command.

```sh
curl -i -X POST "$base/orders/cart/ship/s"
curl "$base/orders/cart/receipts/s"
curl "$base/orders/cart"
curl "$base/metrics"
```

With simulated shipping failure, expect cancellation after release and refund. Omit the flag and use a fresh run ID to see delivery. Retry a request with the same run, ID and command to retrieve its first decision. A conflicting command returns HTTP 409. Refused commands consume a version, so a later attempt needs a fresh ID.

## Blocked orders

The worker uses `StepOrBlock` for unreadable commands. Other orders and committed effects continue. A blocked order still returns HTTP 202 for the pending command and counts toward the backlog. Use the [store recovery API](../../../workflow/README.md#isolate-a-failed-command) to inspect it and retry after deploying a compatible decoder. The demo exposes no administrative HTTP route.

## Recovery drill

1. Stop the worker. Preserve the workflow store, processor file and instance IDs. Inspect commands and effects in /metrics. A leased effect still counts.
2. Restart with the same settings. Wait for the 15-second lease to expire. The worker resends the stable run/action key. The ledger returns the stored outcome, then the worker durably admits that outcome before acknowledging the effect. Never infer success from a timeout.
3. Check the client's receipt and current phase. An early shipping attempt remains refused. Only a confirmed charge and reservation permit shipment. On definitive shipping failure, release inventory before refunding. A stale result cannot close a rollback.
4. Confirm both queues drain and review the processor operations table. Attempts count deliveries, while each successful row counts one logical operation. Reconcile unresolved errors by key before resuming. Never manually clear the pending action.

Run `bash tests/postgres/verify.sh` to kill worker subprocesses after the processor commits the charge and refund on both workflow drivers. [The Go test](../../../tests/postgres/checkout_test.go) checks the public HTTP handler, attempts and logical successes. [The Lean model](../proof/CheckoutService.lean) covers the confirmation gate and reverse rollback under matching acknowledgements. It assumes that processor outcomes are truthful. The reference uses the generated Order control transitions and stores the compensation stack in the portable snapshot.

## Cancel an order

Before shipping starts, submit `POST /orders/{run}/cancel/{id}` and poll the usual receipt. Retry with the same ID. A committed cancellation stops new forward work. An issued charge or reservation can still execute or return late. During `cancelling` the worker reconciles that operation under its original key. It releases confirmed stock before refunding a confirmed charge. A charge alone takes the `refund-only` path. Check the live order for the terminal `cancelled` phase. The receipt records the phase when cancellation was accepted.

Shipping and delivered orders refuse cancellation with `too-late`. Definitive shipping failure still starts automatic rollback. Deploy upgraded workers together before sending cancellation commands. Earlier versions cannot restore the new intermediate phases. The Go snapshot embeds [saga.Cancellation](../../../saga/README.md#cancellation-in-portable-workflows), preserving its existing JSON field names. Go callers constructing snapshot literals should initialize the embedded field.

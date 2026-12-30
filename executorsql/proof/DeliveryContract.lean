import DeliveryModel

namespace DeliveryContract
open DeliveryModel ExecutorDelivery

/-- One head, one current generation, with an exclusive expiry boundary. -/
def ownership : Prop :=
  (∀ q c now, authorized q c now = true ↔
    q.pending.head? = some c.key ∧ c.epoch = q.epoch ∧ now < q.expires) ∧
  ∀ q a b now, authorized q a now → authorized q b now → a = b

/-- A successful replacement retains every pending key, starts a fresh
generation and excludes all older tokens. No current lease can be taken. -/
def transfer : Prop := ∀ q now deadline later c,
  claim q now deadline = some (later,c) →
  q.expires ≤ now ∧ later.pending = q.pending ∧ q.pending.head? = some c.key ∧
  q.epoch < later.epoch ∧ authorized later c now = true ∧
  (∀ old time, old.epoch ≤ q.epoch → authorized later old time = false) ∧
  (∀ t d, t < deadline → claim later t d = none)

/-- Only an authorized acknowledgment removes one occurrence. The same
claim cannot consume the following occurrence, even with repeated actions. -/
def advancement : Prop := ∀ q c now,
  (authorized q c now = false → ack q c now = q) ∧
  (authorized q c now = true →
    q.pending = c.key :: (ack q c now).pending ∧
    ∀ t, authorized (ack q c now) c t = false)

/-- No grant may skip a parked or delayed head or exceed the saved limit.
A blocked workflow cannot suppress another workflow's eligible claim. -/
def retryAdmission : Prop := ∀ s now deadline,
  ((s.parked ≠ none ∨ now < s.ready ∨ (s.limit ≠ 0 ∧ s.limit ≤ s.attempts)) →
    acquire s now deadline = none ∧ ∀ y, chooseWork s y now deadline = acquire y now deadline) ∧
  ∀ next t, acquire s now deadline = some (next,t) →
    s.queue.pending.head? = some t.key ∧ next.queue.pending = s.queue.pending ∧
    next.attempts = s.attempts+1 ∧ (s.limit = 0 ∨ next.attempts ≤ s.limit)

/-- Reporting failure never advances delivery. A live claim either schedules
its deadline or parks with that exact generation. A stale report is inert. -/
def failureBoundary : Prop := ∀ s c now due stop,
  let next := retryHead s c now due stop
  next.queue.pending = s.queue.pending ∧
  (authorized s.queue c now = false → next = s) ∧
  (authorized s.queue c now = true →
    (∀ later, authorized next.queue c later = false) ∧
    (stop = true ∨ s.limit ≤ s.attempts → next.parked = some c) ∧
    (stop = false → s.attempts < s.limit → next.ready = due))

/-- Only a matching parking ticket releases work. A requeue leaves the key
sequence unchanged and cannot revive a completed occurrence. -/
def requeueSafety : Prop := ∀ s ticket,
  let next := requeue s ticket
  next.queue = s.queue ∧
  (s.parked ≠ some ticket → next = s) ∧
  (s.parked = some ticket → next.parked = none ∧ next.attempts = 0 ∧ next.ready = 0) ∧
  ∀ c now, authorized s.queue c now = true →
    requeue (finish s c now) ticket = finish s c now

end DeliveryContract

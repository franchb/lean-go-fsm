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

end DeliveryContract

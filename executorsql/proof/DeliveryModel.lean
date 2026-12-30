import ExecutorDelivery

namespace DeliveryModel
open ExecutorDelivery

abbrev Key := String × String × Nat

structure Token where
  key : Key
  epoch : UInt64
  deriving DecidableEq

/-- A locked workflow. Epoch zero means no claim has been issued. -/
structure Queue where
  pending : List Key
  epoch : UInt64
  expires : UInt64

def authorized (q : Queue) (c : Token) (now : UInt64) : Bool :=
  current (decide (q.pending.head? = some c.key)) c.epoch q.epoch now q.expires

def claim (q : Queue) (now deadline : UInt64) : Option (Queue × Token) :=
  match q.pending with
  | [] => none
  | key :: _ =>
    if available now q.expires && decide (now < deadline) && decide (q.epoch < q.epoch + 1) then
      some (⟨q.pending,q.epoch+1,deadline⟩, ⟨key,q.epoch+1⟩)
    else none

def ack (q : Queue) (c : Token) (now : UInt64) : Queue :=
  if authorized q c now then ⟨q.pending.tail,q.epoch,0⟩ else q

/-- Counts include the current grant. A zero limit permits manual parking
with no automatic retry policy. -/
structure Scheduled where
  queue : Queue
  attempts : Nat
  limit : Nat
  ready : UInt64
  parked : Option Token

def canRun (s : Scheduled) (now : UInt64) : Bool :=
  permitted s.parked.isSome now s.ready &&
    decide (s.limit = 0 ∨ s.attempts < s.limit)

def acquire (s : Scheduled) (now deadline : UInt64) : Option (Scheduled × Token) :=
  if canRun s now then
    (claim s.queue now deadline).map (fun (q,t) => ({s with queue := q, attempts := s.attempts+1},t))
  else none

def retryHead (s : Scheduled) (c : Token) (now due : UInt64) (stop : Bool) : Scheduled :=
  if authorized s.queue c now then
    let released := {s.queue with expires := 0}
    if stop ∨ s.limit ≤ s.attempts then {s with queue := released, parked := some c}
    else {s with queue := released, ready := due}
  else s

def requeue (s : Scheduled) (ticket : Token) : Scheduled :=
  if s.parked = some ticket then {s with attempts := 0, ready := 0, parked := none} else s

def finish (s : Scheduled) (c : Token) (now : UInt64) : Scheduled :=
  if authorized s.queue c now then ⟨ack s.queue c now,0,0,0,none⟩ else s

/-- A worker tries the next workflow only when this one has no eligible call. -/
def chooseWork (x y : Scheduled) (now deadline : UInt64) :=
  (acquire x now deadline).or (acquire y now deadline)

end DeliveryModel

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

end DeliveryModel

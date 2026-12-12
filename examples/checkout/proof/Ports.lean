import Checkout

namespace Ports

inductive Kind where | pack | ship
  deriving DecidableEq

structure Message where
  receiver : String
  id : Nat
  kind : Kind
  afterID : Option Nat

def key (m : Message) := (m.receiver, m.id)

def produces (m : Message) : Prop :=
  match m.kind with
  | .pack => m.afterID = none
  | .ship => ∃ n, m.afterID = some n

def accepts (m : Message) : Prop :=
  (m.kind = .pack ∧ m.afterID = none) ∨
  (m.kind = .ship ∧ m.afterID ≠ none)

def ordered (received : List Message) (m : Message) : Prop :=
  ∀ n, m.afterID = some n → ∃ p ∈ received,
    key p = (m.receiver,n) ∧ p.kind = .pack

/-- The two local specifications read only their own log. -/
inductive Local (allowed : Message → Prop) : List Message → Prop where
  | start : Local allowed []
  | append {xs m} : Local allowed xs → allowed m → ordered xs m →
      key m ∉ xs.map key → Local allowed (xs ++ [m])

/-- Delivery may lag, reorder independent messages or retry. A delivery
only enters the applied log when the key is new for its receiver. -/
inductive Linked : List Message → List Message → Prop where
  | start : Linked [] []
  | send {sent applied m} : Linked sent applied → produces m →
      ordered sent m → key m ∉ sent.map key → Linked (sent ++ [m]) applied
  | receive {sent applied m} : Linked sent applied → m ∈ sent →
      ordered applied m → key m ∉ applied.map key → Linked sent (applied ++ [m])

namespace Contract
def compatible : Prop := ∀ m, produces m → accepts m

def projections : Prop := ∀ sent applied, Linked sent applied →
  Local produces sent ∧ Local accepts applied

def causal : Prop := ∀ sent applied, Linked sent applied →
  (∀ m ∈ applied, m ∈ sent) ∧ (applied.map key).Nodup
end Contract
end Ports

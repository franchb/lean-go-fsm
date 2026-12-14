import Approval

namespace TypedDifference

/-- A vertex is a reachable pair of finite control/data configurations.
Observations encode availability, reason, normalized state, data and effects. -/
structure Graph where
  initial : Nat
  inputs : List Nat
  next : Nat → Nat → Nat
  oldObs : Nat → Nat → String
  newObs : Nat → Nat → String

def agrees (g : Graph) (v : Nat) : List Nat → Prop
  | [] => True
  | x :: xs => g.oldObs v x = g.newObs v x ∧ agrees g (g.next v x) xs

def valid (g : Graph) (xs : List Nat) : Prop := ∀ x ∈ xs, x ∈ g.inputs

/-- The distance label of a discovered successor is at most one greater.
Closure is required for every edge below the distinguishing depth. -/
def certificate (g : Graph) (seen : Nat → Prop) (depth : Nat → Nat) (bound : Nat → Prop) :=
  seen g.initial ∧ depth g.initial = 0 ∧
  ∀ v, seen v → ∀ x ∈ g.inputs, bound (depth v + 1) →
    g.oldObs v x = g.newObs v x ∧ seen (g.next v x) ∧ depth (g.next v x) ≤ depth v + 1

namespace Contract

/-- A witness that replays differently and has a closed earlier search
frontier is a shortest difference over the declared input alphabet. -/
def minimal : Prop := ∀ g seen depth witness,
  valid g witness → ¬ agrees g g.initial witness →
  certificate g seen depth (· < witness.length) →
  ∀ xs, valid g xs → ¬ agrees g g.initial xs → witness.length ≤ xs.length

/-- A closed search with matching outputs establishes agreement on
every finite trace over this alphabet, without a trace length bound. -/
def exhaustive : Prop := ∀ g seen depth, certificate g seen depth (fun _ => True) →
  ∀ xs, valid g xs → agrees g g.initial xs
end Contract

end TypedDifference

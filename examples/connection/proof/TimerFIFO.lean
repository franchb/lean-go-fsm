import Connection

namespace TimerFIFO

/-- A due poll fixes a position after a finite prefix of older commands.
Each successful dispatch may append an arbitrary batch of arrivals. -/
inductive Work where
  | command (id : Nat)
  | due (generation : Nat)
  deriving DecidableEq

def serve (arrivals : Nat → List Nat) : Nat → List Work → List Work
  | 0, _ => []
  | _ + 1, [] => []
  | n + 1, head :: tail =>
    head :: serve (fun i => arrivals (i+1)) n (tail ++ (arrivals 0).map Work.command)

def reserve (before : List Nat) (generation : Nat) (after : List Work) :=
  before.map Work.command ++ .due generation :: after

def emit (active : Option Nat) : Work → Option Nat
  | .command _ => none
  | .due g => if active = some g then some g else none

namespace Contract

/-- Later arrivals cannot overtake the reserved slot under successful FIFO service. -/
def service : Prop := ∀ arrivals (before : List Nat) generation after,
  serve arrivals (before.length + 1) (reserve before generation after) =
    before.map Work.command ++ [.due generation]

/-- An earlier cancellation or replacement suppresses emission at the slot. -/
def invalidated : Prop := ∀ arrivals (before : List Nat) g after active,
  active ≠ some g →
  (serve arrivals (before.length + 1) (reserve before g after)).filterMap (emit active) = []

end Contract

end TimerFIFO

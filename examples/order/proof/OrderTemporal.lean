import OrderContract

namespace OrderTemporal

/-- Allowed successors up to the first goal. A non-goal dead end fails. -/
def check {S : Type} (next : S → List S) (safe goal : S → Bool) : Nat → S → Bool
  | 0, s => safe s && goal s
  | n+1, s => safe s && (goal s || (!(next s).isEmpty && (next s).all (check next safe goal n)))

/-- Universal bounded until, requiring safety also at the goal. -/
inductive Until {S : Type} (next : S → List S) (safe goal : S → Bool) : Nat → S → Prop where
  | finish {n s} : safe s = true → goal s = true → Until next safe goal n s
  | advance {n s} : safe s = true → goal s = false → next s ≠ [] →
      (∀ t ∈ next s, Until next safe goal n t) → Until next safe goal (n+1) s

open Order

def events : List Event := [.Pay,.Ship,.Deliver,.Cancel,.Refund]

def next (s : State) : List State :=
  (events.filter (enabled s)).map (fun e => (step s e).1)

def safe (s : State) : Bool :=
  !OrderContract.terminal s || (next s).isEmpty

namespace Contract

def sound : Prop := ∀ (S : Type) (edges : S → List S) inv goal n s,
  check edges inv goal n s = true → Until edges inv goal n s

def complete : Prop := ∀ (S : Type) (edges : S → List S) inv goal n s,
  Until edges inv goal n s → check edges inv goal n s = true

/-- The alternate startup fixture enables a silent Ship loop. Characterize
both machines: that loop is exactly what breaks universal progress. -/
def four : Prop := (∀ s, Until next safe OrderContract.terminal 4 s) ↔
  enabled .Created .Ship = false

def tight : Prop :=
  (machine.run [.Pay,.Ship,.Cancel]).1 = .Refunding ∧
  OrderContract.terminal .Refunding = false ∧
  check next safe OrderContract.terminal 3 .Created = false

def covers : Prop := ∀ s t, t ∈ next s ↔
  ∃ e, enabled s e = true ∧ (step s e).1 = t

end Contract
end OrderTemporal

import OrderOutcomes

namespace OrderConformance
open Order OrderOutcomes LeanGoFsm

/-- Endpoints of the complete export. A test recreates the handled prefix
before exercising an endpoint in a fresh instance. -/
abbrev Suite := List (State × Event)

def Complete (xs : Suite) : Prop :=
  ∀ s, machine.Reachable s → ∀ e, (s, e) ∈ xs

def selected (xs : Suite) (accepted : Bool) :=
  xs.filter fun p => enabled p.1 p.2 == accepted

def pairs (xs : Suite) :=
  xs.flatMap fun p => (Fintype.elems (α := Event)).map fun e => (p.1, p.2, e)

def endpoints : Suite :=
  machine.reachableStates.val.eraseDups.flatMap fun s =>
    (Fintype.elems (α := Event)).map (s, ·)

namespace Contract

def partition : Prop := ∀ xs, Complete xs → ∀ s, machine.Reachable s → ∀ e b,
  (s, e) ∈ selected xs b ↔ enabled s e = b

/-- Both serial orders can be read from the same complete table, including
the lookup in the state reached by the first command. -/
def races : Prop := ∀ xs, Complete xs → ∀ s, machine.Reachable s → ∀ a b,
  (s, a, b) ∈ pairs xs ∧ (s, b, a) ∈ pairs xs ∧
  ((step s a).1, b) ∈ xs ∧ ((step s b).1, a) ∈ xs

def size : Prop := Complete endpoints ∧ endpoints.length = 30 ∧ (pairs endpoints).length = 150

/-- Reopen the committed mailbox and repeat the same ID and event.
The returned decision is the original one, with no new work or intents. -/
def retry : Prop := ∀ xs, Complete xs → ∀ box c rest, machine.Reachable box.state →
  box.pending = c :: rest → lookup box c.id = none →
  (box.state, c.event) ∈ xs ∧
  let saved := consume box true
  admit saved c.id c.event =
    (saved, some ⟨c, box.version + 1, enabled box.state c.event⟩)

end Contract
end OrderConformance

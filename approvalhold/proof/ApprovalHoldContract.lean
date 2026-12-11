import ApprovalHold

namespace ApprovalHoldContract
open ApprovalHold

def observe (s : State) (d : Data) (i : Input) :=
  let r := stepInput s d i
  ((r.state, r.data), r.actions.toList)

def prepare : Prop := ∀ s d, observe s d .Prepare =
  if s = .Pending then ((s, d), [.Busy])
  else if d.attempt < 0xffffffffffffffff then
    ((.Pending, {d with attempt := d.attempt + 1}), [.Requested])
  else ((s, d), [.Exhausted])

def decideHold (approve : Bool) (owner attempt : UInt64) : Input :=
  if approve then .Approve owner attempt else .Cancel owner attempt

def resolve : Prop := ∀ s d approve owner attempt,
  observe s d (decideHold approve owner attempt) =
    if s = .Pending ∧ owner = d.owner ∧ attempt = d.attempt then
      ((.Idle, d), [if approve then .Released else .Withdrawn])
    else ((s, d), [])

def run (s : State) (d : Data) : List Input → (State × Data) × List (List Action)
  | [] => ((s, d), [])
  | i :: rest =>
    let (next, emitted) := observe s d i
    let (last, later) := run next.1 next.2 rest
    (last, emitted :: later)

/-- Even after another workflow has prepared an equal-numbered attempt, arbitrary
commands cannot make one of the first workflow's decisions valid for it. -/
def foreignSilent : Prop := ∀ s d owner, owner ≠ d.owner → ∀ future approve attempt,
  let last := (run s d future).1
  observe last.1 last.2 (decideHold approve owner attempt) = (last, [])

/-- Once decided, neither approval nor cancellation can consume the token again,
including after arbitrarily many later holds and competing decisions. -/
def decidedOnce : Prop := ∀ d first future later,
  let after := (observe .Pending d (decideHold first d.owner d.attempt)).1
  let last := (run after.1 after.2 future).1
  observe last.1 last.2 (decideHold later d.owner d.attempt) = (last, [])

structure Saved where
  phase : State
  owner : UInt64
  attempt : UInt64

def save (s : State) (d : Data) : Saved := ⟨s, d.owner, d.attempt⟩
def restore (v : Saved) : State × Data := (v.phase, ⟨v.owner, v.attempt⟩)

def restorePreserves : Prop := ∀ s d future,
  let (s', d') := restore (save s d)
  run s' d' future = run s d future

end ApprovalHoldContract

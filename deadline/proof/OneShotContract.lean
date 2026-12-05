import OneShot

namespace OneShotContract
open OneShot

def observe (s : State) (d : Data) (i : Input) :=
  let r := stepInput s d i
  ((r.state, r.data), r.actions.toList)

def entryExit : Prop := (∀ s d due,
  if s = .Inactive ∧ d.activation < 0xffffffffffffffff then
    observe s d (.Enter due) = ((.Armed, ⟨d.activation + 1, due⟩), [])
  else observe s d (.Enter due) = ((s, d), [])) ∧
  (∀ s d, s ≠ .Inactive → observe s d .Exit = ((.Inactive, ⟨d.activation, 0⟩), []))

def dueAndOwned : Prop := ∀ s d token now,
  if s = .Armed ∧ token = d.activation ∧ d.due ≤ now then
    observe s d (.Deliver token now) = ((.Spent, ⟨token, 0⟩), [.Timeout])
  else observe s d (.Deliver token now) = ((s, d), [])

def run (s : State) (d : Data) : List Input → (State × Data) × List (List Action)
  | [] => ((s, d), [])
  | i :: rest =>
    let (next, emitted) := observe s d i
    let (last, later) := run next.1 next.2 rest
    (last, emitted :: later)

/-- After consumption, the same token cannot fire again, even across exits and re-entries. -/
def oneShot : Prop := ∀ s d token now,
  (observe s d (.Deliver token now)).2 = [.Timeout] → ∀ future later,
    let after := (observe s d (.Deliver token now)).1
    let last := (run after.1 after.2 future).1
    observe last.1 last.2 (.Deliver token later) = (last, [])

/-- The modeled snapshot records the absolute due tick and the last issued activation. -/
structure Saved where
  phase : State
  activation : UInt64
  due : UInt64

def save (s : State) (d : Data) : Saved := ⟨s, d.activation, d.due⟩
def restore (saved : Saved) : State × Data := (saved.phase, ⟨saved.activation, saved.due⟩)

def remaining (s : State) (d : Data) (now : UInt64) : Option Nat :=
  if s = .Armed then some (d.due.toNat - now.toNat) else none

def restorePreserves : Prop := ∀ s d before now, before ≤ now → ∀ future,
  let (s', d') := restore (save s d)
  remaining s' d' now = remaining s d now ∧
  (s = .Armed → d'.due.toNat - now.toNat ≤ d.due.toNat - before.toNat) ∧
  run s' d' future = run s d future

end OneShotContract

import Recurring

namespace RecurringContract
open Recurring

def observe (s : State) (d : Data) (i : Input) :=
  let r := stepInput s d i
  ((r.state, r.data), r.actions.toList)

def entryExit : Prop := (∀ s d now p, observe s d (.Enter now p) =
  if s = .Armed then ((s, d), [])
  else if p = 0 then ((s, d), [.BadPeriod])
  else if d.activation < limit ∧ now.toNat + p.toNat < UInt64.size then
    ((.Armed, ⟨d.activation + 1, now + p, p⟩), [])
  else ((s, d), [.Overflow])) ∧
  (∀ s d, observe s d .Exit = ((.Inactive, ⟨d.activation, 0, 0⟩), []))

/-- The first strictly later scheduled tick, calculated with unbounded integers. -/
def nextDue (due period now : Nat) := due + ((now - due) / period + 1) * period

def delivery : Prop := ∀ s d activation scheduled now,
  observe s d (.Deliver activation scheduled now) =
    if s = .Armed ∧ activation = d.activation ∧ scheduled = d.due ∧ d.due ≤ now ∧ 0 < d.period then
      let next := nextDue d.due.toNat d.period.toNat now.toNat
      if next < UInt64.size then ((.Armed, {d with due := UInt64.ofNat next}), [.Tick])
      else ((s, d), [.Overflow])
    else ((s, d), [])

/-- Each accepted delivery stays on the original grid, even after earlier coalescing. -/
def cadence : Prop := ∀ d activation scheduled now origin k,
  d.due.toNat = origin + k * d.period.toNat →
  let r := observe .Armed d (.Deliver activation scheduled now)
  r.2 = [.Tick] →
  let next := r.1.2.due.toNat
  now.toNat < next ∧ (∃ j, next = origin + j * d.period.toNat) ∧
    ∀ j, now.toNat < origin + j * d.period.toNat → next ≤ origin + j * d.period.toNat

def run (s : State) (d : Data) : List Input → (State × Data) × List (List Action)
  | [] => ((s, d), [])
  | i :: rest =>
    let (next, emitted) := observe s d i
    let (last, later) := run next.1 next.2 rest
    (last, emitted :: later)

def noDuplicate : Prop := ∀ s d activation scheduled now,
  (observe s d (.Deliver activation scheduled now)).2 = [.Tick] → ∀ future later,
    let after := (observe s d (.Deliver activation scheduled now)).1
    let last := (run after.1 after.2 future).1
    observe last.1 last.2 (.Deliver activation scheduled later) = (last, [])

/-- Exit retires every occurrence of this activation, including ones that never fired. -/
def exitRetires : Prop := ∀ s d slot future later,
  let after := (observe s d .Exit).1
  let last := (run after.1 after.2 future).1
  observe last.1 last.2 (.Deliver d.activation slot later) = (last, [])

structure Saved where
  phase : State
  activation : UInt64
  due : UInt64
  period : UInt64

def save (s : State) (d : Data) : Saved := ⟨s, d.activation, d.due, d.period⟩
def restore (saved : Saved) : State × Data := (saved.phase, ⟨saved.activation, saved.due, saved.period⟩)

def restorePreserves : Prop := ∀ s d future,
  let (phase, data) := restore (save s d)
  run phase data future = run s d future

end RecurringContract

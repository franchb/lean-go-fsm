import Connection

namespace DurableTimer

structure Alarm where
  generation : Nat
  due : Nat
  input : String

/-- A slot is scoped to a run and timer name. Generation is the arm's commit version. -/
abbrev Slot := Option Alarm

def fire (slot : Slot) (token now : Nat) (idle : Bool) : Slot × Option String :=
  match slot with
  | none => (none, none)
  | some a =>
    if idle && token == a.generation && a.due <= now then (none, some a.input)
    else (slot, none)

def cancel (_ : Slot) : Slot := none

def arm (_ : Slot) (a : Alarm) : Slot := some a

namespace Contract

/-- Only an idle run with a matching generation at or after its deadline can enqueue. -/
def eligibility : Prop := ∀ slot token now idle input,
  (fire slot token now idle).2 = some input ↔
    ∃ a, slot = some a ∧ a.generation = token ∧ a.due ≤ now ∧ idle = true ∧ input = a.input

/-- A committed cancellation suppresses attempts at every time. -/
def cancelled : Prop := ∀ slot token now idle,
  (fire (cancel slot) token now idle).2 = none

/-- A stale worker cannot consume a replacement even after its due time. -/
def replaced : Prop := ∀ (old fresh : Alarm) now idle, old.generation < fresh.generation →
  fire (arm (some old) fresh) old.generation now idle = (some fresh, none)

/-- Successful admission consumes the slot. A competing attempt cannot emit again. -/
def once : Prop := ∀ slot token now idle input, (fire slot token now idle).2 = some input →
  ∀ other later ready, (fire (fire slot token now idle).1 other later ready).2 = none

end Contract

end DurableTimer

import DurableTimer

namespace TimerOwnership

open DurableTimer

/-- Activation keys identify visits, including repeated entries into a state. -/
structure SlotOwner where
  state : String
  visit : Nat
  deriving DecidableEq

structure Owned where
  owner : SlotOwner
  alarm : Alarm

def retain (active : List SlotOwner) (a : Owned) : Slot :=
  if a.owner ∈ active then some a.alarm else none

namespace Contract

/-- An exited activation cannot deliver a callback, even if already due. -/
def exit : Prop := ∀ active (a : Owned) token now, a.owner ∉ active →
  (fire (retain active a) token now true).2 = none

/-- A surviving activation preserves the exact arm, even across sibling exits. -/
def keep : Prop := ∀ active (a : Owned), a.owner ∈ active → retain active a = some a.alarm

/-- Re-entry does not revive the old visit, and its stale callback cannot consume a replacement. -/
def reentry : Prop := ∀ (state : String) (oldVisit newVisit : Nat) (old fresh : Alarm) now,
  oldVisit ≠ newVisit → old.generation < fresh.generation →
  let previous := retain [⟨state,newVisit⟩] ⟨⟨state,oldVisit⟩,old⟩
  previous = none ∧ fire (arm previous fresh) old.generation now true = (some fresh, none)

end Contract

end TimerOwnership

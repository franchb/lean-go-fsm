import ApprovalHoldContract

namespace ApprovalHoldProofs
open ApprovalHold ApprovalHoldContract

theorem prepare_spec : prepare := by
  intro s d
  cases s <;> by_cases h : d.attempt < 0xffffffffffffffff <;>
    simp [observe, stepInput, classify, h, update, stepResult, Actions.toList]

theorem decision_spec : resolve := by
  intro s d approve owner attempt
  cases approve <;> cases s <;> by_cases ho : owner = d.owner <;>
    by_cases ha : attempt = d.attempt <;>
    simp [decideHold, observe, stepInput, classify, decision, ho, ha, update, stepResult, Actions.toList]

/-- Every step preserves identity. The attempt high-water mark increases only on
a fresh request, and an idle attempt can become pending only by increasing it. -/
private def protectedFrom (owner attempt : UInt64) (s : State) (d : Data) :=
  owner ≠ d.owner ∨ attempt < d.attempt ∨ (attempt = d.attempt ∧ s = .Idle)

private theorem decision_protects (owner attempt : UInt64) (s : State) (d : Data)
    (h : protectedFrom owner attempt s d) (approve : Bool) (o a : UInt64) :
    let next := (observe s d (decideHold approve o a)).1
    protectedFrom owner attempt next.1 next.2 := by
  rw [decision_spec]
  split
  · rcases h with foreign | older | ⟨eq, _⟩
    · exact Or.inl foreign
    · exact Or.inr (Or.inl older)
    · exact Or.inr (Or.inr ⟨eq, rfl⟩)
  · exact h

private theorem step_protects (owner attempt : UInt64) (s : State) (d : Data) (i : Input)
    (h : protectedFrom owner attempt s d) :
    let next := (observe s d i).1
    protectedFrom owner attempt next.1 next.2 := by
  cases i with
  | Approve o a => exact decision_protects _ _ _ _ h true o a
  | Cancel o a => exact decision_protects _ _ _ _ h false o a
  | Prepare =>
    rw [prepare_spec]
    split
    · exact h
    · split
      · rename_i room
        have inc := UInt64.lt_add_one (UInt64.ne_of_lt room)
        rcases h with foreign | older | ⟨rfl, _⟩
        · exact Or.inl foreign
        · exact Or.inr (Or.inl (UInt64.lt_trans older inc))
        · exact Or.inr (Or.inl inc)
      · exact h

private theorem silent_after (owner attempt : UInt64) (s : State) (d : Data) (future : List Input)
    (h : protectedFrom owner attempt s d) (approve : Bool) :
    let last := (run s d future).1
    observe last.1 last.2 (decideHold approve owner attempt) = (last, []) := by
  induction future generalizing s d with
  | nil =>
    change observe s d _ = ((s, d), [])
    rw [decision_spec, ite_eq_right]
    intro ⟨pending, sameOwner, sameAttempt⟩
    rcases h with foreign | older | ⟨_, idle⟩
    · exact foreign sameOwner
    · exact UInt64.ne_of_lt older sameAttempt
    · simp_all
  | cons i rest ih => exact ih _ _ (step_protects _ _ _ _ i h)

theorem foreign_silent : foreignSilent := by
  intro s d o foreign future approve attempt
  exact silent_after o attempt s d future (Or.inl foreign) approve

theorem decided_once : decidedOnce := by
  intro d first future later
  dsimp only
  have decided := decision_spec .Pending d first d.owner d.attempt
  simp only at decided
  rw [decided]
  exact silent_after d.owner d.attempt .Idle d future (Or.inr (Or.inr ⟨rfl, rfl⟩)) later

theorem restore_preserves : restorePreserves := by intro s d future; rfl

end ApprovalHoldProofs

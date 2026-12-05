import OneShotContract

namespace OneShotProofs
open OneShot OneShotContract

theorem entry_exit : entryExit := by
  constructor
  · intro s d due
    by_cases h : d.activation < 0xffffffffffffffff <;> cases s <;>
      simp [h, observe, stepInput, classify, enabled, stepResult, Actions.toList]
  · intro s d active
    cases s <;> simp_all [observe, stepInput, classify, enabled, stepResult, Actions.toList]

theorem due_and_owned : dueAndOwned := by
  intro s d token now
  by_cases id : token = d.activation <;> by_cases due : d.due ≤ now <;> cases s <;>
    simp [id, due, observe, stepInput, classify, enabled, stepResult, Actions.toList]

private def retired (token : UInt64) (s : State) (d : Data) :=
  token < d.activation ∨ (token = d.activation ∧ s ≠ .Armed)

private theorem stays_retired (token : UInt64) (s : State) (d : Data) (i : Input)
    (old : retired token s d) :
    retired token (observe s d i).1.1 (observe s d i).1.2 := by
  cases i with
  | Enter due =>
    by_cases h : d.activation < 0xffffffffffffffff
    · have inc := UInt64.lt_add_one (UInt64.ne_of_lt h)
      rcases old with older | ⟨rfl, inactive⟩
      · cases s <;> simp [observe, stepInput, classify, enabled, stepResult, h, retired,
          older, UInt64.lt_trans older inc]
      · cases s <;> simp_all [observe, stepInput, classify, enabled, stepResult, retired]
    · cases s <;> simpa [observe, stepInput, classify, enabled, stepResult, h] using old
  | Exit => cases s <;> simp_all [observe, stepInput, classify, enabled, stepResult, retired]
  | Deliver id now =>
    have spec := due_and_owned s d id now
    split at spec
    · rename_i h
      rcases h with ⟨rfl, rfl, _⟩
      simp_all [retired]
    · simpa only [spec] using old

private theorem run_retired (token : UInt64) (s : State) (d : Data) (inputs : List Input)
    (h : retired token s d) : retired token (run s d inputs).1.1 (run s d inputs).1.2 := by
  induction inputs generalizing s d with
  | nil => exact h
  | cons i rest ih => exact ih _ _ (stays_retired token s d i h)

theorem one_shot : oneShot := by
  intro s d token now fired future later
  have spec := due_and_owned s d token now
  split at spec
  · simp only [spec] at *
    have old := run_retired token .Spent ⟨token, 0⟩ future (Or.inr ⟨rfl, by decide⟩)
    have silent := due_and_owned (run .Spent ⟨token, 0⟩ future).1.1
      (run .Spent ⟨token, 0⟩ future).1.2 token later
    split at silent
    · rename_i active
      rcases old with older | ⟨_, idle⟩
      · exact False.elim (UInt64.ne_of_lt older active.2.1)
      · exact False.elim (idle active.1)
    · exact silent
  · simp [spec] at fired

theorem restore_preserves : restorePreserves := by
  intro s d before now monotone future
  exact ⟨rfl, fun _ => Nat.sub_le_sub_left (UInt64.le_iff_toNat_le.mp monotone) _, rfl⟩

end OneShotProofs

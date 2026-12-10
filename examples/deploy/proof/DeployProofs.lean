import DeployContract

namespace DeployProofs
open Deploy DeployContract

private theorem inc (a : UInt64) (h : a < 0xffffffffffffffff) : a < a + 1 :=
  UInt64.lt_add_one (UInt64.ne_of_lt h)

theorem prepare_holds_source : prepare := by
  intro s d
  rcases d with ⟨a, p⟩
  by_cases h : a < 0xffffffffffffffff <;> cases s <;> cases p <;>
    simp [h, inc, observe, stepInput, classify, rejectionReason, eventKind, enabled, stepResult,
      update, Actions.toList, bindEffect]

theorem held_until_decision : heldUntilDecision := by
  intro a i hApprove hCancel
  cases i with
  | Promote | Retire | Rollback =>
    simp [observe, explainInput, stepInput, classify, rejectionReason, eventKind, enabled, stepResult,
      Actions.toList]
  | Approve t =>
    have : t ≠ a := fun h => hApprove (by rw [h])
    simp [this, observe, explainInput, stepInput, classify, rejectionReason, decision, eventKind,
      enabled, stepResult, Actions.toList]
  | Cancel t =>
    have : t ≠ a := fun h => hCancel (by rw [h])
    simp [this, observe, explainInput, stepInput, classify, rejectionReason, decision, eventKind,
      enabled, stepResult, Actions.toList]

theorem commit_once : commitOnce := by
  intro a
  simp [observe, explainInput, stepInput, classify, rejectionReason, decision, eventKind, enabled,
    stepResult, update, Actions.toList, bindEffect]

theorem cancel_keeps_source : cancelKeepsSource := by
  intro a
  simp [observe, explainInput, stepInput, classify, rejectionReason, decision, eventKind, enabled,
    stepResult, update, Actions.toList, bindEffect]

theorem decided_token_retired : decidedTokenRetired := by
  intro a i h
  rcases h with rfl | rfl <;>
    simp [Retired, observe, stepInput, classify, rejectionReason, decision, eventKind, enabled,
      stepResult, update]

private theorem retired_decision_silent (t : UInt64) (s : State) (d : Data) (old : Retired t d) :
    observe s d (.Approve t) = ((s, d), []) ∧ observe s d (.Cancel t) = ((s, d), []) ∧
      enabledInput s d (.Approve t) = false ∧ enabledInput s d (.Cancel t) = false := by
  rcases d with ⟨a, p⟩
  have ne : ¬ (p = true ∧ t = a) := by
    rcases old with older | ⟨rfl, idle⟩
    · exact fun h => UInt64.ne_of_lt older h.2
    · simp_all
  cases s <;> cases p <;>
    simp_all [observe, enabledInput, stepInput, classify, rejectionReason, decision, eventKind,
      enabled, stepResult, Actions.toList]

private theorem preserved (t : UInt64) (s : State) (d : Data) (i : Input) (old : Retired t d) :
    Retired t (stepInput s d i).data := by
  rcases d with ⟨a, p⟩
  cases i with
  | Promote =>
    by_cases fresh : a < 0xffffffffffffffff
    · have higher := inc a fresh
      rcases old with older | ⟨rfl, idle⟩
      · cases s <;> cases p <;> simp_all [Retired, stepInput, classify, rejectionReason, eventKind,
          enabled, stepResult, update, UInt64.lt_trans older higher]
      · cases s <;> simp_all [Retired, stepInput, classify, rejectionReason, eventKind, enabled,
          stepResult, update]
    · cases s <;> cases p <;> simpa [Retired, stepInput, classify, rejectionReason, eventKind, enabled,
        stepResult, fresh] using old
  | Approve u | Cancel u =>
    by_cases eq : u = a <;> cases s <;> cases p <;>
      simp_all [Retired, stepInput, classify, rejectionReason, decision, eventKind, enabled,
        stepResult, update]
  | Retire | Rollback =>
    cases s <;> cases p <;> simp_all [Retired, stepInput, classify, rejectionReason, eventKind,
      enabled, stepResult, update]

theorem stale_token_silent : staleTokenSilent := by
  intro t s d old inputs
  induction inputs generalizing s d with
  | nil => exact retired_decision_silent t s d old
  | cons i rest ih => exact ih _ _ (preserved t s d i old)

private theorem accepted_enabled (s : State) (d : Data) (i : Input)
    (h : rejectionReason s d i = .None) : enabled s (eventKind i) = true := by
  cases e : enabled s (eventKind i)
  · simp [rejectionReason, e] at h
  · rfl

theorem explanation_erases : explanationErases := by
  intro s d i
  refine ⟨rfl, ?_⟩
  show rejectionReason s d i = .None ↔ enabled s (classify s d i) = true
  unfold classify
  by_cases h : rejectionReason s d i = .None
  · simpa [h] using accepted_enabled s d i h
  · cases s <;> simp [h, enabled]

theorem restore_preserves : restorePreserves := by
  intro s d inputs
  rfl

end DeployProofs

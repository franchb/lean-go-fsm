import WorkflowHistory

namespace WorkflowHistory.Proofs

theorem reconstruction : Contract.reconstruction := by
  intro step s inputs
  induction inputs generalizing s with
  | nil => rfl
  | cons input rest ih => simp [record, replay, ih, dispatch]

theorem checkedResult : Contract.checkedResult := by
  intro step s history final
  induction history generalizing s with
  | nil => simp [replay, dispatch]
  | cons e rest ih =>
    rcases e with ⟨input,d⟩
    intro h
    simp only [replay] at h
    split at h
    · exact ih _ h
    · contradiction

theorem divergence : Contract.divergence := by
  intro step s input expected rest h
  simp [replay, h]

end WorkflowHistory.Proofs

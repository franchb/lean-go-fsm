import WorkflowAdapter

namespace WorkflowAdapter.Proofs

open Upload UploadContract

theorem agreement : Contract.agreement := by
  intro s d i
  have h : (explainInput s d i).reason = .None ↔ enabledInput s d i = true :=
    UploadProofs.exact_rejection s d i .None
  refine ⟨rfl, ?_, rfl, (UploadProofs.exact_rejection s d i _).mp rfl, rfl⟩
  simp [adapt,h]

theorem refusal : Contract.refusal := by
  intro s d i h
  have rejected : (explainInput s d i).reason ≠ .None := by simpa [adapt] using h
  obtain ⟨state,data,_,effects⟩ := UploadProofs.rejection_is_quiet s d i rejected
  exact ⟨Prod.ext state data,effects⟩

end WorkflowAdapter.Proofs

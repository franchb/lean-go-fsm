import TypedConformance

namespace TypedConformance.Proofs

open Upload Upload.Fixtures

theorem coverage : Contract.coverage := by
  refine ⟨by decide +kernel, rfl, ?_⟩
  intro k
  cases k <;> decide +kernel

theorem reasons : Contract.reasons := by
  unfold Contract.reasons
  decide +kernel

theorem agreement : Contract.agreement := by
  intro s d i
  exact ⟨guard_agreement s d i, rfl, rfl, rfl, rfl⟩

end TypedConformance.Proofs

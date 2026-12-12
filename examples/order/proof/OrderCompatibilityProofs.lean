import OrderCompatibility

namespace OrderCompatibility.Proofs

theorem migration : Contract.migration := by
  constructor
  · intro s _
    rfl
  · intro o n h op
    unfold related at h
    subst o
    exact ⟨rfl,rfl⟩

theorem history : Contract.history := by
  intro s ops
  exact LeanGoFsm.Migration.Contract.after_restore migration s trivial ops

end OrderCompatibility.Proofs

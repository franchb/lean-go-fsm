import DeployGateContract

namespace DeployGateProofs
open LeanGoFsm DeployGateContract

theorem ordered_guards : orderedGuards := by
  intro I F B _ r rs x fallback
  exact ⟨fun h => by simp [FaultChoice.select, h], fun h => by simp [FaultChoice.select, h],
    fun code h => by simp [FaultChoice.select, h]⟩

theorem boolean_agreement : booleanAgreement := fun _ _ _ _ => FaultChoice.fault_free_agreement

theorem parallel_fault : parallelFault := fun _ _ _ _ => FaultChoice.discard_on_fault

theorem public_step : publicStep := by
  intro s e
  cases s <;> cases e <;> exact ⟨rfl, rfl⟩

theorem ready_sibling_fault : readySiblingFault := ⟨rfl, rfl, rfl⟩

end DeployGateProofs

import ApprovalContract

namespace ApprovalProofs
open Approval ApprovalContract

theorem exclusive_approval : exclusiveApproval := by
  intro score
  have mem : score ∈ scores := List.mem_map.mpr
    ⟨score.toNat, List.mem_range.mpr score.toNat_lt_size, UInt8.ofNat_toNat⟩
  obtain ⟨covered, disjoint⟩ := decision.valid score mem
  exact ⟨covered, disjoint rfl⟩

theorem selected_branch : selectedBranch := fun score => decision.first_match score .Ignore

theorem public_decision : publicDecision := by
  intro score d
  by_cases low : score < 70
  · simp [low, stepInput, decision, stepResult, enabled, Actions.toList]
  · have high : 70 ≤ score := UInt8.not_lt.mp low
    simp [low, high, stepInput, decision, stepResult, enabled, Actions.toList]

end ApprovalProofs

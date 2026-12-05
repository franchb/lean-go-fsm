import CheckoutContract

namespace CheckoutProofs
open Checkout CheckoutChart CheckoutContract

theorem startup_agreement : startup := by
  have agrees : (config startResult.state, startResult.actions.toList.map effect) =
      checkout.start queueRank queue_decreases := by decide +kernel
  exact ⟨agrees, rfl, agrees ▸ checkout.start_spec queueRank queue_decreases⟩

theorem macrostep_agreement : macrostepAgreement := by
  intro s e
  constructor
  · cases s <;> cases e <;> rfl
  · let first := checkout.burst (config s) (.inl (input e))
    have agrees : (config (stepResult s e).state, (stepResult s e).actions.toList.map effect) =
        checkout.step queueRank queue_decreases (config s) (input e) := by
      cases s <;> cases e <;> decide +kernel
    refine ⟨first.1, first.2, (checkout.burst_iff ..).1 rfl, ?_⟩
    rw [agrees]
    exact checkout.step_spec queueRank queue_decreases (config s) (input e)

theorem audit_before_cancel : auditBeforeCancel := by unfold auditBeforeCancel; decide +kernel

end CheckoutProofs

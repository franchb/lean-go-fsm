import CheckoutContract

namespace CheckoutProofs
open Checkout CheckoutChart CheckoutContract

theorem startup_agreement : startup := by exact ⟨by decide +kernel, rfl, rfl⟩

theorem macrostep_agreement : macrostepAgreement := by
  intro s e
  constructor
  · cases s <;> cases e <;> rfl
  · have agrees : (config (stepResult s e).state, (stepResult s e).actions.toList.map effect) =
        workflow.step rank decreasing (config s) (input e) := by
      cases s <;> cases e <;> decide +kernel
    have h := workflow.finish_spec rank decreasing (workflow.dispatch (config s) (input e))
    change _ = workflow.finish _ _ _ at agrees
    rw [← agrees] at h
    exact h

end CheckoutProofs

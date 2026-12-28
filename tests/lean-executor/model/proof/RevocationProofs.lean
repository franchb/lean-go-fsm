import RevocationContract

namespace RevocationProofs
open Revocation RevocationContract

theorem oneRequest : singleNotification := by
  intro s e
  cases s <;> cases e <;> decide +kernel

theorem invalidateFirst : firstInvalidation := by
  intro e
  cases e <;> decide +kernel

theorem unshareBeforeBegin : sharingRemoved := by
  intro e
  cases e <;> decide +kernel

theorem retryOnlyRequests : retryEffects := by
  intro s
  cases s <;> decide +kernel

theorem confirmPending : revocationConfirmed := by
  intro s e
  cases s <;> cases e <;> decide +kernel

theorem repeatConfirmation : idempotentConfirmation := by
  unfold idempotentConfirmation
  decide +kernel

theorem expiryFinal : expiredRefuses := by
  refine ⟨rfl, ?_⟩
  intro e
  cases e <;> rfl

theorem noResurrection : terminalStable := by
  intro s terminal events
  have silent (e : Event) : machine.step s e = (s, []) := by
    rcases terminal with rfl | rfl <;> cases e <;> rfl
  induction events with
  | nil => rfl
  | cons e es ih => simp [LeanGoFsm.Machine.runFrom, silent, ih]

end RevocationProofs

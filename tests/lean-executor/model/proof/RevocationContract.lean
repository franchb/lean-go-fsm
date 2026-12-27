import Revocation

namespace RevocationContract
open Revocation

/-- Each request or retry emits exactly one notification. No other command emits one. -/
def singleNotification : Prop := ∀ s e,
  (step s e).2.count .RequestRevocation =
    if (s = .Active ∧ (e = .Revoke ∨ e = .Bulk)) ∨ (s = .Pending ∧ e = .Retry) then 1 else 0

/-- Revocation starts by invalidating access before working on shares. -/
def firstInvalidation : Prop := ∀ e, e = .Revoke ∨ e = .Bulk →
  enabled initialState e = true ∧ (step initialState e).1 = .Pending ∧
    (step initialState e).2.head? = some .Invalidate

/-- Remove the expected number of shares before recording the revocation. -/
def sharingRemoved : Prop := ∀ e, e = .Revoke ∨ e = .Bulk →
  let actions := (step .Active e).2
  .BeginRevocation ∈ actions ∧
    (actions.takeWhile (· != .BeginRevocation)).count .Unshare = (if e = .Bulk then 2 else 1)

/-- Only pending requests can be retried. A retry emits just RequestRevocation. -/
def retryEffects : Prop := ∀ s,
  enabled s .Retry = decide (s = .Pending) ∧
  step s .Retry = (s, if s = .Pending then [.RequestRevocation] else [])

/-- Only a confirmation of a pending request can enter the revoked state. -/
def revocationConfirmed : Prop := ∀ s e, s ≠ .Revoked →
  ((step s e).1 = .Revoked ↔ s = .Pending ∧ e = .Confirm)

/-- Repeating a confirmation is accepted without any further work. -/
def idempotentConfirmation : Prop :=
  enabled .Revoked .Confirm = true ∧ step .Revoked .Confirm = (.Revoked, [])

/-- Expiry ends access locally. All subsequent commands are refused. -/
def expiredRefuses : Prop :=
  step .Active .Expire = (.Expired, [.Invalidate]) ∧ ∀ e, enabled .Expired e = false

/-- Neither terminal state can be left or emit effects on any later trace. -/
def terminalStable : Prop := ∀ s, s = .Revoked ∨ s = .Expired →
  ∀ events, machine.runFrom s events = (s, [])

end RevocationContract

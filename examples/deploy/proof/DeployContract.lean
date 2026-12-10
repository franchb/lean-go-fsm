import Deploy

namespace DeployContract
open Deploy

abbrev Session := State × Data

def observe (s : State) (d : Data) (i : Input) : Session × List Effect :=
  let r := stepInput s d i
  ((r.state, r.data), r.actions.toList.map (bindEffect s d i r.state r.data))

def runFrom (s : State) (d : Data) : List Input → Session × List (List Effect)
  | [] => ((s, d), [])
  | i :: rest =>
    let (next, effects) := observe s d i
    let (last, later) := runFrom next.1 next.2 rest
    (last, effects :: later)

/-- Prepare keeps the source state, issues a fresh token and only asks for a
decision. Every other promotion leaves the session unchanged with no effects. -/
def prepare : Prop := ∀ s d,
  if s = .Staged ∧ d.pending = false ∧ d.attempt < 0xffffffffffffffff then
    d.attempt < d.attempt + 1 ∧
    observe s d .Promote = ((.Staged, ⟨d.attempt + 1, true⟩), [⟨.RequestApproval, d.attempt + 1⟩])
  else observe s d .Promote = ((s, d), [])

/-- While a hold is pending, only a decision carrying its token changes the
session. Competing commands are busy, and the destination effects stay deferred. -/
def heldUntilDecision : Prop := ∀ a i, i ≠ .Approve a → i ≠ .Cancel a →
  observe .Staged ⟨a, true⟩ i = ((.Staged, ⟨a, true⟩), []) ∧
  (i = .Promote ∨ i = .Retire → (explainInput .Staged ⟨a, true⟩ i).reason = .Busy)

/-- A matching commit applies the saved transition and emits its commit-time
effect once. Approving the same token again is rejected and emits nothing. -/
def commitOnce : Prop := ∀ a,
  observe .Staged ⟨a, true⟩ (.Approve a) = ((.Live, ⟨a, false⟩), [⟨.Release, a⟩]) ∧
  observe .Live ⟨a, false⟩ (.Approve a) = ((.Live, ⟨a, false⟩), []) ∧
  (explainInput .Live ⟨a, false⟩ (.Approve a)).reason = .Unavailable

/-- Cancellation keeps the source state and releases the hold. A late approval
for that token is then rejected as no longer held. -/
def cancelKeepsSource : Prop := ∀ a,
  observe .Staged ⟨a, true⟩ (.Cancel a) = ((.Staged, ⟨a, false⟩), [⟨.Withdraw, a⟩]) ∧
  observe .Staged ⟨a, false⟩ (.Approve a) = ((.Staged, ⟨a, false⟩), []) ∧
  (explainInput .Staged ⟨a, false⟩ (.Approve a)).reason = .NotHeld

/-- A token is retired when a newer hold was issued or its own hold was decided. -/
def Retired (t : UInt64) (d : Data) : Prop :=
  t < d.attempt ∨ (t = d.attempt ∧ d.pending = false)

/-- Committing or cancelling a hold retires its token. -/
def decidedTokenRetired : Prop := ∀ a i, (i = .Approve a ∨ i = .Cancel a) →
  Retired a (observe .Staged ⟨a, true⟩ i).1.2

/-- After any future input sequence, a decision carrying a retired token is
rejected, leaves the session unchanged and emits no effects. -/
def staleTokenSilent : Prop := ∀ t s d, Retired t d → ∀ inputs,
  let last := (runFrom s d inputs).1
  observe last.1 last.2 (.Approve t) = (last, []) ∧
    observe last.1 last.2 (.Cancel t) = (last, []) ∧
    enabledInput last.1 last.2 (.Approve t) = false ∧
    enabledInput last.1 last.2 (.Cancel t) = false

/-- The reason is diagnostic only. Acceptance agrees with `enabledInput`, and
dropping the reason gives the ordinary typed step. -/
def explanationErases : Prop := ∀ s d i,
  (explainInput s d i).result = stepInput s d i ∧
  ((explainInput s d i).reason = .None ↔ enabledInput s d i = true)

structure Saved where
  phase : State
  attempt : UInt64
  pending : Bool

def save (s : State) (d : Data) : Saved := ⟨s, d.attempt, d.pending⟩
def restore (saved : Saved) : Session := (saved.phase, ⟨saved.attempt, saved.pending⟩)

/-- Restoring a saved pending hold preserves every future result and effect. -/
def restorePreserves : Prop := ∀ s d inputs,
  let (phase, data) := restore (save s d)
  runFrom phase data inputs = runFrom s d inputs

end DeployContract

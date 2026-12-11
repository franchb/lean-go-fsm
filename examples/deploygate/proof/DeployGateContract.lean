import DeployGate

namespace DeployGateContract
open LeanGoFsm DeployGateModel

/-- Only a miss consults later rows. Passing selects the named branch, and a fault reports its code. -/
def orderedGuards : Prop := ∀ (I F B : Type) [Fintype F] (r : FaultChoice.Row I F B) rs x fallback,
  let outcome := FaultChoice.select (r :: rs) x fallback
  (r.guard x = .pass → outcome = .ok r.branch) ∧
  (r.guard x = .miss → outcome = FaultChoice.select rs x fallback) ∧
  (∀ code, r.guard x = .fault code → outcome = .error code)

/-- Every fault-free selection agrees with the existing ordered Boolean selector. -/
def booleanAgreement : Prop := ∀ (I F B : Type) [Fintype F] (rows : List (FaultChoice.Row I F B)) x fallback,
  (∀ row ∈ rows, ∀ code, row.guard x ≠ .fault code) →
  FaultChoice.select rows x fallback = .ok (GuardedChoice.select (rows.map FaultChoice.Row.boolean) none x fallback)

/-- At the first fault, dispatch uses the original snapshot and bypasses the entire normal commit. -/
def parallelFault : Prop := ∀ (S F P R : Type) (s : S) (earlier later : List (S → Except F P))
  (faulting : S → Except F P) (code : F) (commit : S → List P → R) (onFault : S → F → R),
  (∀ r ∈ earlier, ∃ p, r s = .ok p) → faulting s = .error code →
  FaultChoice.dispatch s (earlier ++ faulting :: later) commit onFault = onFault s code

def config : DeployGate.State → Config
  | .Staged => .Staged | .NotesReady => .NotesReady | .Live => .Live | .Review => .Review | .Error => .Error
  | .LiveWithNotes => .LiveWithNotes | .ReviewWithNotes => .ReviewWithNotes | .ErrorNotesReady => .ErrorNotesReady

def observation : DeployGate.Event → Observation
  | .PrepareNotes => .PrepareNotes | .Allow => .Allow | .Deny => .Deny | .Unavailable => .Unavailable

def effect : DeployGate.Action → Effect
  | .Publish => .Publish | .QueueReview => .QueueReview | .ReportUnavailable => .ReportUnavailable
  | .PublishNotes => .PublishNotes

/-- Every generated state and event agrees with the region model on availability, destination and effects. -/
def publicStep : Prop := ∀ s e,
  let r := DeployGate.stepResult s e
  DeployGate.enabled s e = enabled (config s) (observation e) ∧
    (config r.state, r.actions.toList.map effect) = step (config s) (observation e)

/-- A sibling that would publish keeps its notes ready on a fault, and only the error is emitted. -/
def readySiblingFault : Prop :=
  publisher .NotesReady = .ok .publishNotes ∧
  let r := DeployGate.stepResult .NotesReady .Unavailable
  r.state = .ErrorNotesReady ∧ r.actions.toList = [.ReportUnavailable]

end DeployGateContract

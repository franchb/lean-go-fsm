import FaultChoice
import LeanGoFsm.Specialize

namespace DeployGateModel
open LeanGoFsm

-- The sibling publishes release notes. A fault keeps uncommitted notes ready
-- even though the deployment itself enters its error state.
inductive Config where
  | Staged | NotesReady | Live | Review | Error | LiveWithNotes | ReviewWithNotes | ErrorNotesReady
  deriving DecidableEq, Repr

inductive Observation where
  | PrepareNotes | Allow | Deny | Unavailable
  deriving DecidableEq, Repr

inductive Effect where
  | Publish | QueueReview | ReportUnavailable | PublishNotes
  deriving DecidableEq, Repr

inductive Fault where | policyUnavailable
  deriving DecidableEq

instance : Fintype Fault := ⟨[.policyUnavailable], by intro f; cases f; decide⟩
instance : Fintype Observation :=
  ⟨[.PrepareNotes, .Allow, .Deny, .Unavailable], by intro e; cases e <;> decide⟩
instance : Fintype Effect :=
  ⟨[.Publish, .QueueReview, .ReportUnavailable, .PublishNotes], by intro e; cases e <;> decide⟩

inductive Plan where | idle | publishNotes | release | review
  deriving DecidableEq

def policy : Observation → FaultChoice.Verdict Fault
  | .Allow => .pass
  | .Unavailable => .fault .policyUnavailable
  | _ => .miss

/-- A policy miss falls back to review. A policy fault bypasses that fallback. -/
def gate (observation : Observation) (_ : Config) : Except Fault Plan :=
  FaultChoice.select [⟨"release policy", policy, .release⟩] observation .review

def publisher (before : Config) : Except Fault Plan :=
  .ok (if before = .NotesReady then .publishNotes else .idle)

def commit (_ : Config) (plans : List Plan) : Config × List Effect :=
  let notes := plans.contains .publishNotes
  let effects := if notes then [Effect.PublishNotes] else []
  if plans.contains .release then
    (if notes then .LiveWithNotes else .Live, effects ++ [.Publish])
  else
    (if notes then .ReviewWithNotes else .Review, effects ++ [.QueueReview])

def errorRoute (before : Config) : Fault → Config × List Effect
  | .policyUnavailable => (if before = .NotesReady then .ErrorNotesReady else .Error, [.ReportUnavailable])

def enabled : Config → Observation → Bool
  | .Staged, _ => true
  | .NotesReady, .PrepareNotes => false
  | .NotesReady, _ => true
  | _, _ => false

def step (s : Config) (e : Observation) : Config × List Effect :=
  if !enabled s e then (s, []) else
  match e with
  | .PrepareNotes => (.NotesReady, [])
  | observation => FaultChoice.dispatch s [publisher, gate observation] commit errorRoute

def configs : List Config :=
  [.Staged, .NotesReady, .Live, .Review, .Error, .LiveWithNotes, .ReviewWithNotes, .ErrorNotesReady]

-- Use each nullary constructor's final name as its public table ID.
private def idName [Repr α] (a : α) := ((reprStr a).splitOn ".").getLast!

def table := FlatTable.ofSteps configs (.Staged, []) enabled step idName idName idName

end DeployGateModel

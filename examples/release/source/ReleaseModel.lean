import LeanGoFsm.ParallelCompletion

namespace ReleaseModel
open LeanGoFsm

fsm Gate where
  states [Pending, Approved]
  events [Approve, Reopen, Skip]
  actions [ApproveGate, ReopenGate]
  initial Pending
  transitions {
    Pending on Approve => Approved emits [ApproveGate],
    Approved on Reopen => Pending emits [ReopenGate]
  } default stay

inductive Observation where
  | ApproveBuild | ApproveSecurity | ApproveBoth | ApproveBuildReopenSecurity | ReopenBuildApproveSecurity
  deriving DecidableEq, Repr

instance : Fintype Observation :=
  ⟨[.ApproveBuild, .ApproveSecurity, .ApproveBoth, .ApproveBuildReopenSecurity, .ReopenBuildApproveSecurity],
   by intro e; cases e <;> decide⟩

def buildInput : Observation → Gate.Event
  | .ApproveSecurity => .Skip
  | .ReopenBuildApproveSecurity => .Reopen
  | .ApproveBuild | .ApproveBoth | .ApproveBuildReopenSecurity => .Approve

def securityInput : Observation → Gate.Event
  | .ApproveBuild => .Skip
  | .ApproveBuildReopenSecurity => .Reopen
  | .ApproveSecurity | .ApproveBoth | .ReopenBuildApproveSecurity => .Approve

def gateHandlers : Machine.Handlers Gate.machine :=
  ⟨Gate.enabled, by intro s e h; cases s <;> cases e <;> first | rfl | contradiction⟩

abbrev Pair := Gate.State × Gate.State
abbrev RegionAction := Gate.Action ⊕ Gate.Action

def release : ParallelCompletion Pair Observation RegionAction where
  regions := Gate.machine.syncProduct Gate.machine buildInput securityInput
  allFinal s := s.1 == .Approved && s.2 == .Approved

def handlers := Gate.machine.syncProductHandlers Gate.machine buildInput securityInput gateHandlers gateHandlers

def stateName : Option Pair → String
  | some (.Pending, .Pending) => "Waiting"
  | some (.Approved, .Pending) => "BuildOnly"
  | some (.Pending, .Approved) => "SecurityOnly"
  | some (.Approved, .Approved) => "BothApproved"
  | none => "Published"

def eventName : Observation → String
  | .ApproveBuild => "ApproveBuild" | .ApproveSecurity => "ApproveSecurity" | .ApproveBoth => "ApproveBoth"
  | .ApproveBuildReopenSecurity => "ApproveBuildReopenSecurity"
  | .ReopenBuildApproveSecurity => "ReopenBuildApproveSecurity"

def actionName : RegionAction ⊕ Unit → String
  | .inl (.inl .ApproveGate) => "BuildApproved" | .inl (.inl .ReopenGate) => "BuildReopened"
  | .inl (.inr .ApproveGate) => "SecurityApproved" | .inl (.inr .ReopenGate) => "SecurityReopened"
  | .inr () => "Publish"

def table := release.table handlers stateName eventName actionName

end ReleaseModel

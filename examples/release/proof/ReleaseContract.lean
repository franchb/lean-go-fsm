import Release

namespace ReleaseContract
open LeanGoFsm Release ReleaseModel

def configuration : State → Option Pair
  | .Waiting => some (.Pending, .Pending)
  | .BuildOnly => some (.Approved, .Pending)
  | .SecurityOnly => some (.Pending, .Approved)
  | .Published => none

def observation : Event → Observation
  | .ApproveBuild => .ApproveBuild | .ApproveSecurity => .ApproveSecurity | .ApproveBoth => .ApproveBoth
  | .ApproveBuildReopenSecurity => .ApproveBuildReopenSecurity
  | .ReopenBuildApproveSecurity => .ReopenBuildApproveSecurity

def effect : Action → RegionAction ⊕ Unit
  | .BuildApproved => .inl (.inl .ApproveGate) | .BuildReopened => .inl (.inl .ReopenGate)
  | .SecurityApproved => .inl (.inr .ApproveGate) | .SecurityReopened => .inl (.inr .ReopenGate)
  | .Publish => .inr ()

def startup : Prop :=
  initialState = .Waiting ∧ startResult.state = initialState ∧ startResult.actions.toList = []

def traceAgreement : Prop := ∀ s es,
  (configuration (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    release.machine.runFrom (configuration s) (es.map observation)

def enabledAgreement : Prop := ∀ s e, enabled s e =
  (configuration s).elim false (fun pair => handlers.enabled pair (observation e))

/-- The publish decision uses both updated region states, even for a mixed observation. -/
def committedJoin : Prop := ∀ s e, match configuration s with
  | none => step s e = (s, [])
  | some (b, g) => (step s e).2.contains .Publish =
      ((Gate.step b (buildInput (observation e))).1 == .Approved &&
       (Gate.step g (securityInput (observation e))).1 == .Approved)

def publishCount : Prop := ∀ s es, ((machine.runFrom s es).2.count .Publish) =
  if s = .Published then 0 else if (machine.runFrom s es).1 = .Published then 1 else 0

end ReleaseContract

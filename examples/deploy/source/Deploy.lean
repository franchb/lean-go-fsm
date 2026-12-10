import LeanGoFsm.DSL

-- A staged release holds its promotion in Staged until an approval commits it.
fsm Deploy where
  states [Staged, Live, Retired]
  events [Hold, Commit, Cancel, Retire, Rollback, Ignore]
  actions [RequestApproval, Release, Withdraw, Archive, Revert]
  initial Staged
  transitions {
    Staged on Hold => Staged emits [RequestApproval],
    Staged on Commit => Live emits [Release],
    Staged on Cancel => Staged emits [Withdraw],
    Staged on Retire => Retired emits [Archive],
    Live on Rollback => Staged emits [Revert]
  } default stay

namespace Deploy

/-- `attempt` is the last issued hold token and survives every commit, cancel
and restore. `pending` records that the hold with that token awaits a decision. -/
structure Data where
  attempt : UInt64
  pending : Bool
  deriving DecidableEq, Repr

inductive Input where
  | Promote
  | Approve (attempt : UInt64)
  | Cancel (attempt : UInt64)
  | Retire
  | Rollback
  deriving DecidableEq, Repr

inductive RejectionReason where
  | None | Unavailable | Busy | NotHeld | StaleToken | Exhausted
  deriving DecidableEq, Repr

def eventKind : Input → Event
  | .Promote => .Hold
  | .Approve _ => .Commit
  | .Cancel _ => .Cancel
  | .Retire => .Retire
  | .Rollback => .Rollback

def decision (d : Data) (t : UInt64) : RejectionReason :=
  if d.pending then (if t = d.attempt then .None else .StaleToken) else .NotHeld

/-- Availability comes first. A held release rejects competing commands as busy.
A decision must carry the token of the hold that is still pending. -/
def rejectionReason (s : State) (d : Data) (i : Input) : RejectionReason :=
  if !enabled s (eventKind i) then .Unavailable else
    match i with
    | .Promote =>
        if d.pending then .Busy
        else if d.attempt < 0xffffffffffffffff then .None else .Exhausted
    | .Approve t => decision d t
    | .Cancel t => decision d t
    | .Retire => if d.pending then .Busy else .None
    | .Rollback => .None

set_option backward.match.sparseCases false in
def classify (s : State) (d : Data) (i : Input) : Event :=
  match rejectionReason s d i with
  | .None => eventKind i
  | _ => .Ignore

def enabledInput (s : State) (d : Data) (i : Input) : Bool :=
  enabled s (classify s d i)

set_option backward.match.sparseCases false in
def update (d : Data) : Event → Data
  | .Hold => ⟨d.attempt + 1, true⟩
  | .Commit => ⟨d.attempt, false⟩
  | .Cancel => ⟨d.attempt, false⟩
  | _ => d

structure InputResult where
  state : State
  data : Data
  actions : Actions

def stepInput (s : State) (d : Data) (i : Input) : InputResult :=
  let e := classify s d i
  let r := stepResult s e
  ⟨r.state, if enabled s e then update d e else d, r.actions⟩

/-- Every effect carries the hold token that was current when it was emitted. -/
structure Effect where
  kind : Action
  attempt : UInt64
  deriving DecidableEq

def bindEffect (_ : State) (_before : Data) (_ : Input) (_ : State) (after : Data) (a : Action) : Effect :=
  ⟨a, after.attempt⟩

structure ExplainedInput where
  reason : RejectionReason
  result : InputResult

def explainInput (s : State) (d : Data) (i : Input) : ExplainedInput :=
  ⟨rejectionReason s d i, stepInput s d i⟩

end Deploy

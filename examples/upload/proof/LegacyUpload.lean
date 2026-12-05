import LegacyUploadChart

specialize_fsm LegacyUpload from LegacyUploadChart.table with_nodes LegacyUploadChart.nodes

namespace LegacyUpload

structure Data where
  part : UInt32
  attempt : UInt64
  deriving DecidableEq, Repr

inductive Input where
  | Begin (part : UInt32)
  | Sent (attempt : UInt64)
  | Ack (part : UInt32) (attempt : UInt64)
  | Timeout (attempt : UInt64)
  | Pause
  | Resume (attempt : UInt64)
  | Cancel
  deriving DecidableEq, Repr

/-- Every input maps to exactly one finite event. Tokens increase when arming a
new attempt, so a delayed timer from a previous attempt can never match it. -/
def classify (d : Data) (input : Input) : Event :=
  match input with
  | .Begin _ => .Begin
  | .Sent token => if d.attempt < token then .Sent else .Ignore
  | .Ack part token => if d.part = part then (if d.attempt = token then .Ack else .Ignore) else .Ignore
  | .Timeout token => if d.attempt = token then .Timeout else .Ignore
  | .Pause => .Pause
  | .Resume token => if d.attempt < token then .Resume else .Ignore
  | .Cancel => .Cancel

def enabledInput (state : State) (d : Data) (input : Input) : Bool :=
  enabled state (classify d input)

def update (state : State) (d : Data) (input : Input) (event : Event) : Data :=
  if enabled state event then
    match input with
    | .Begin part => { d with part }
    | .Sent token => { d with attempt := token }
    | .Ack _ _ => d
    | .Timeout _ => d
    | .Pause => d
    | .Resume token => { d with attempt := token }
    | .Cancel => d
  else d

structure InputResult where
  state : State
  data : Data
  actions : Actions

def stepInput (state : State) (d : Data) (input : Input) : InputResult :=
  let event := classify d input
  let result := stepResult state event
  ⟨result.state, update state d input event, result.actions⟩

/-- A durable command captures the part and attempt at emission time. -/
structure Effect where
  kind : Action
  payload : Data

def bindInitialEffect (_ : State) (initial : Data) (action : Action) : Effect := ⟨action, initial⟩

def bindEffect (_ : State) (before : Data) (_input : Input) (_ : State) (after : Data) (action : Action) : Effect :=
  match action with
  | .SendPart => ⟨.SendPart, after⟩
  | .ArmTimer => ⟨.ArmTimer, after⟩
  | .CancelTimer => ⟨.CancelTimer, before⟩
  | .Commit => ⟨.Commit, after⟩
  | .Abandon => ⟨.Abandon, after⟩

end LegacyUpload

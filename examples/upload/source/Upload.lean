import UploadChart

specialize_fsm Upload from UploadChart.table with_nodes UploadChart.nodes

namespace Upload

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

inductive RejectionReason where
  | None | Unavailable | NonfreshSent | NonfreshResume | WrongPart | StaleAck | FutureAck | WrongTimeout
  deriving DecidableEq, Repr

def eventKind : Input → Event
  | .Begin _ => .Begin | .Sent _ => .Sent | .Ack .. => .Ack | .Timeout _ => .Timeout
  | .Pause => .Pause | .Resume _ => .Resume | .Cancel => .Cancel

/-- Check availability before inspecting payloads. An acknowledgement for the
wrong part belongs to another transfer, regardless of its attempt number. -/
def rejectionReason (s : State) (d : Data) (i : Input) : RejectionReason :=
  if !enabled s (eventKind i) then .Unavailable else
    match i with
    | .Sent t => if d.attempt < t then .None else .NonfreshSent
    | .Resume t => if d.attempt < t then .None else .NonfreshResume
    | .Ack p t =>
        if d.part = p then
          if d.attempt = t then .None else if t < d.attempt then .StaleAck else .FutureAck
        else .WrongPart
    | .Timeout t => if d.attempt = t then .None else .WrongTimeout
    | .Begin _ | .Pause | .Cancel => .None

structure ExplainedInput where
  reason : RejectionReason
  result : InputResult

def explainInput (s : State) (d : Data) (i : Input) : ExplainedInput :=
  ⟨rejectionReason s d i, stepInput s d i⟩

end Upload

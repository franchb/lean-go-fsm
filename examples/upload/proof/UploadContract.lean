import Upload.Fixtures
import LeanGoFsm.Effects

namespace UploadContract
open Upload

def config : State → UploadChart.Config
  | .IdleFresh => (.Idle, none, ())
  | .CancelledFresh => (.Cancelled, none, ())
  | .SendingFresh => (.Sending, none, ())
  | .AwaitingAckFresh => (.AwaitingAck, none, ())
  | .SendingAfterSending => (.Sending, some .Sending, ())
  | .AwaitingAckAfterSending => (.AwaitingAck, some .Sending, ())
  | .PausedAfterSending => (.Paused, some .Sending, ())
  | .CancelledAfterSending => (.Cancelled, some .Sending, ())
  | .SendingAfterAwaitingAck => (.Sending, some .AwaitingAck, ())
  | .AwaitingAckAfterAwaitingAck => (.AwaitingAck, some .AwaitingAck, ())
  | .PausedAfterAwaitingAck => (.Paused, some .AwaitingAck, ())
  | .CancelledAfterAwaitingAck => (.Cancelled, some .AwaitingAck, ())
  | .DoneAfterAwaitingAck => (.Done, some .AwaitingAck, ())

def signal : Event → UploadChart.Signal
  | .Begin => .Begin | .Sent => .Sent | .Ack => .Ack | .Timeout => .Timeout
  | .Pause => .Pause | .Resume => .Resume | .Cancel => .Cancel | .Ignore => .Ignore

def effect : Action → UploadChart.Effect
  | .SendPart => .SendPart | .ArmTimer => .ArmTimer | .CancelTimer => .CancelTimer
  | .Commit => .Commit | .Abandon => .Abandon

def traceAgreement : Prop := ∀ s es,
  (config (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    UploadChart.chart.runFrom (config s) (es.map signal)

/-- Pause stores the current grandchild's leaf node. Resume from that complete
configuration enters the saved leaf and emits its exact entry actions. -/
def deepResume : Prop := ∀ s,
  let leaf := (config s).1
  leaf = .Sending ∨ leaf = .AwaitingAck →
  let paused := (stepResult s .Pause).state
  let resumed := stepResult paused .Resume
  (config paused).1 = .Paused ∧
    (config paused).2.get 0 = (UploadChart.chart.path leaf).getLast? ∧
    (config resumed.state).1 = leaf ∧
    resumed.actions.toList = (if leaf = .Sending then [.SendPart] else [.ArmTimer])

def startup : Prop :=
  (config startResult.state, startResult.actions.toList.map effect) = UploadChart.chart.start

def unchanged (s : State) (d : Data) (i : Input) : Prop :=
  (stepInput s d i).state = s ∧ (stepInput s d i).data = d ∧ (stepInput s d i).actions.toList = []

def staleTimeout : Prop := ∀ s d t, t ≠ d.attempt → unchanged s d (.Timeout t)
def wrongAck : Prop := ∀ s d p t, p ≠ d.part ∨ t ≠ d.attempt → unchanged s d (.Ack p t)
def resumeWaiting : Prop := ∀ d t, d.attempt < t →
  (stepInput .PausedAfterAwaitingAck d (.Resume t)).state = .AwaitingAckAfterAwaitingAck ∧
  (stepInput .PausedAfterAwaitingAck d (.Resume t)).actions.toList = [.ArmTimer] ∧
  (stepInput .PausedAfterAwaitingAck d (.Resume t)).data = {d with attempt := t}

def policy : LeanGoFsm.InputPolicy State Data Input Event := ⟨classify, update⟩

def typedRefinement : Prop := ∀ s d i,
  let actual := stepInput s d i
  ((actual.state, actual.data), actual.actions.toList) = machine.stepInput policy s d i

def inputHandlerAgreement : Prop := ∀ s d i,
  enabledInput s d i = (UploadChart.chart.selectHandler (config s).1 (signal (classify d i))).isSome

def sourceNode : Node → UploadChart.Node
  | .Live => .Live | .Idle => .Idle | .Transfer => .Transfer | .Part => .Part | .Sending => .Sending
  | .AwaitingAck => .AwaitingAck | .Paused => .Paused | .Done => .Done | .Cancelled => .Cancelled

def activePathAgreement : Prop := ∀ s n,
  inState s n = (UploadChart.chart.path (config s).1).contains (sourceNode n)

def parentCancel : Prop := ∀ s, UploadChart.Node.Live ∈ UploadChart.chart.path (config s).1 →
  (config (step s .Cancel).1).1 = .Cancelled ∧ (step s .Cancel).2.getLast? = some .Abandon

def effectTrace : Prop := ∀ s d inputs,
  let r := machine.runEffects policy bindEffect s d inputs
  (r.1, r.2.map Effect.kind) = machine.runInputs policy s d inputs

def emittedEffects (s : State) (d : Data) (i : Input) : List Effect :=
  let r := stepInput s d i
  r.actions.toList.map (bindEffect s d i r.state r.data)

def pauseResumeTimers : Prop := ∀ s d t,
  (config s).1 = .AwaitingAck → d.attempt < t →
  let paused := stepInput s d .Pause
  emittedEffects s d .Pause = [⟨.CancelTimer, d⟩] ∧
    emittedEffects paused.state paused.data (.Resume t) = [⟨.ArmTimer, {d with attempt := t}⟩]

def staleTimeoutEffects : Prop := ∀ s d t, t ≠ d.attempt →
  (stepInput s d (.Timeout t)).state = s ∧ (stepInput s d (.Timeout t)).data = d ∧
  emittedEffects s d (.Timeout t) = []

/-- Every typed request has one declared fixture class which predicts availability. -/
def fixturePartition : Prop := ∀ s d i, ∃ k ∈ (LeanGoFsm.Fintype.elems (α := Fixtures.Class)),
  (∀ c, Fixtures.classifyCase s d i = c ↔ c = k) ∧ Fixtures.accepts k = enabledInput s d i

def explainedEffects (s : State) (d : Data) (i : Input) : List Effect :=
  let r := (explainInput s d i).result
  r.actions.toList.map (bindEffect s d i r.state r.data)

def explanationErases : Prop := ∀ s d i,
  (explainInput s d i).result = stepInput s d i ∧ explainedEffects s d i = emittedEffects s d i

/-- Specify each public reason independently of the decision procedure. The
availability and part constraints make precedence explicit for overlapping errors. -/
def reasonApplies (s : State) (d : Data) (i : Input) : RejectionReason → Prop
  | .None => enabledInput s d i = true
  | .Unavailable => enabled s (eventKind i) = false
  | reason => enabled s (eventKind i) = true ∧ match reason, i with
    | .NonfreshSent, .Sent t | .NonfreshResume, .Resume t => t ≤ d.attempt
    | .WrongPart, .Ack p _ => p ≠ d.part
    | .StaleAck, .Ack p t => p = d.part ∧ t < d.attempt
    | .FutureAck, .Ack p t => p = d.part ∧ d.attempt < t
    | .WrongTimeout, .Timeout t => t ≠ d.attempt
    | _, _ => False

def exactRejection : Prop := ∀ s d i code,
  (explainInput s d i).reason = code ↔ reasonApplies s d i code

def rejectionIsQuiet : Prop := ∀ s d i, (explainInput s d i).reason ≠ .None →
  let r := (explainInput s d i).result
  r.state = s ∧ r.data = d ∧ r.actions.toList = [] ∧ explainedEffects s d i = []

end UploadContract

import Transfer

-- The same hierarchy compiled with shallow recording. The public Go example
-- uses deep recording, while the proof contract checks both specializations.
specialize_fsm ShallowTransfer from TransferChart.table .shallow

namespace TransferContract
open Transfer

def config : State → TransferChart.Config
  | .PausedFresh => (.Paused, none, ())
  | .InspectFresh => (.Inspect, none, ())
  | .SendingFresh => (.Sending, none, ())
  | .AwaitingAckFresh => (.AwaitingAck, none, ())
  | .PausedAfterAwaitingAck => (.Paused, some .AwaitingAck, ())
  | .SendingAfterAwaitingAck => (.Sending, some .AwaitingAck, ())
  | .AwaitingAckAfterAwaitingAck => (.AwaitingAck, some .AwaitingAck, ())

def signal : Event → TransferChart.Signal
  | .Start => .Start | .Resume => .Resume | .Sent => .Sent | .Pause => .Pause

def effect : Action → TransferChart.Effect
  | .OpenTransfer => .OpenTransfer | .InspectFile => .InspectFile | .SendPart => .SendPart
  | .ArmTimer => .ArmTimer | .CancelTimer => .CancelTimer

def traceAgreement : Prop := ∀ s es,
  (config (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    (TransferChart.chart .deep).runFrom (config s) (es.map signal)

def shallowConfig : ShallowTransfer.State → TransferChart.Config
  | .PausedFresh => (.Paused, none, ())
  | .InspectFresh => (.Inspect, none, ())
  | .SendingFresh => (.Sending, none, ())
  | .AwaitingAckFresh => (.AwaitingAck, none, ())
  | .PausedAfterWork => (.Paused, some .Work, ())
  | .SendingAfterWork => (.Sending, some .Work, ())
  | .AwaitingAckAfterWork => (.AwaitingAck, some .Work, ())

def shallowSignal : ShallowTransfer.Event → TransferChart.Signal
  | .Start => .Start | .Resume => .Resume | .Sent => .Sent | .Pause => .Pause

def shallowEffect : ShallowTransfer.Action → TransferChart.Effect
  | .OpenTransfer => .OpenTransfer | .InspectFile => .InspectFile | .SendPart => .SendPart
  | .ArmTimer => .ArmTimer | .CancelTimer => .CancelTimer

def shallowTraceAgreement : Prop := ∀ s es,
  let result := ShallowTransfer.machine.runFrom s es
  (shallowConfig result.1, result.2.map shallowEffect) =
    (TransferChart.chart .shallow).runFrom (shallowConfig s) (es.map shallowSignal)

/-- Every external history transition uses the memory after recording its
exits. A recorded node wins over any configured fallback. -/
def slotResolution : Prop := ∀ (L N E A : Type) [DecidableEq N] (k : Nat)
    (c : LeanGoFsm.Statechart L N E A k) (s : LeanGoFsm.Statechart.Config L N k)
    e source owner actions (i : Fin k),
  c.selectHandler s.1 e = some (source, .external (.history owner) actions) →
  c.slot owner = some i →
    let next := (c.step s e).1
    next.1 = match next.2.get i with
      | some recorded => c.initialLeaf recorded
      | none => match c.historyDefault owner with
        | some fallback => fallback.val
        | none => c.initialLeaf owner

/-- The ordinary initial child, the cold history default, and both recording depths. -/
def entryModes : Prop := ∀ d : LeanGoFsm.HistoryDepth,
  let c := TransferChart.chart d
  (c.step c.start.1 .Start).1.1 = .Sending ∧ (c.step c.start.1 .Start).2 = [.OpenTransfer, .SendPart] ∧
  (c.step c.start.1 .Resume).1.1 = .Inspect ∧ (c.step c.start.1 .Resume).2 = [.OpenTransfer, .InspectFile] ∧
  let saved := c.runFrom c.start.1 [.Start, .Sent, .Pause]
  saved.2 = [.OpenTransfer, .SendPart, .ArmTimer, .CancelTimer] ∧
  let expected : TransferChart.Leaf × List TransferChart.Effect := match d with
    | .shallow => (.Sending, [.OpenTransfer, .SendPart])
    | .deep => (.AwaitingAck, [.OpenTransfer, .ArmTimer])
  ((c.step saved.1 .Resume).1.1, (c.step saved.1 .Resume).2) = expected

end TransferContract

import Connection
import LeanGoFsm.Properties
import LeanGoFsm.Deferral

namespace ConnectionContract
open Connection

def noDoubleOpen : Prop := ∀ es, (machine.trace es).count .Open ≤ 1
def closeReachable := machine.bounded_reach (· == .Closed) 2
def closeTerminates : Prop := ∀ s, machine.Reachable s →
    (machine.runFrom s [.Close, .Close]).1 = .Closed

def leaf : State → ConnectionChart.Leaf
  | .Idle => .Idle | .Connecting => .Connecting | .Open => .Open
  | .Closing => .Closing | .Closed => .Closed | .Handshaking => .Handshaking

def signal : Event → ConnectionChart.Signal
  | .Connect => .Connect | .Ready => .Ready | .Close => .Close
  | .Ack => .Ack | .RestartHandshake => .RestartHandshake

def effect : Action → ConnectionChart.Effect
  | .Dial => .Dial | .Open => .Open | .BeginClose => .BeginClose | .Release => .Release
  | .CancelHandshakeTimer => .CancelHandshakeTimer | .ResetHandshake => .ResetHandshake
  | .ArmHandshakeTimer => .ArmHandshakeTimer

def config (s : State) : LeanGoFsm.Statechart.Config ConnectionChart.Leaf ConnectionChart.Node 0 :=
  (leaf s, ())

def chartAgreement : Prop := ∀ s es,
  (config (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    ConnectionChart.chart.runFrom (config s) (es.map signal)

def restartKeepsSocket : Prop := ∀ s,
  if ConnectionChart.Node.Connected ∈ ConnectionChart.chart.path (leaf s) then
    enabled s .RestartHandshake = true ∧ inState s .Connected = true ∧
    step s .RestartHandshake = (.Handshaking,
      (if s = .Handshaking then [.CancelHandshakeTimer] else []) ++ [.ResetHandshake, .ArmHandshakeTimer])
  else enabled s .RestartHandshake = false ∧ step s .RestartHandshake = (s, [])

/-- Every exit cancels the handshake deadline, including an exit followed by entry
in the same step. Only the handshaking leaf owns the timeout that closes the connection. -/
def handshakeDeadline : Prop :=
  (∀ s e, let (next, actions) := step s e
    let reentry := s = .Handshaking ∧ e = .RestartHandshake
    actions.filter (fun a => a == .CancelHandshakeTimer || a == .ArmHandshakeTimer) =
      (if s = .Handshaking ∧ (next ≠ .Handshaking ∨ reentry) then [.CancelHandshakeTimer] else []) ++
      (if next = .Handshaking ∧ (s ≠ .Handshaking ∨ reentry) then [.ArmHandshakeTimer] else [])) ∧
  step .Handshaking .Close = (.Closing, [.CancelHandshakeTimer, .BeginClose])

open LeanGoFsm.Deferral

inductive ClientInput where
  | signal (event : Event)
  | configure (value : String)

inductive ClientAction where
  | transport (action : Action)
  | applyConfig (value : String)

def client : Policy State ClientInput ClientAction where
  capacity := 2
  holding s := inState s .Handshaking
  deferrable | .configure _ => true | .signal _ => false
  step s
    | .configure value => (s, if s = .Open then [.applyConfig value] else [])
    | .signal e => let (next, actions) := step s e; (next, actions.map .transport)

def deferredAccounting : Prop := ∀ {s log}, Execution client s log → ∀ id,
  (log.map (fun d => d.command.id)).count id + (s.pending.map Command.id).count id =
    if 0 < id ∧ id ≤ s.lastID then 1 else 0

def deferredFIFO : Prop := ∀ {s log}, Execution client s log → ∀ next,
  ((release client next s.pending).deliveries.map (fun d => d.command.id)).Pairwise (· < ·)

/-- For arbitrary payloads, check every observation across admission, overflow and release. -/
def handshakeRelease : Prop := ∀ a b c : String,
  let first : Command ClientInput := ⟨1, .configure a⟩
  let second : Command ClientInput := ⟨2, .configure b⟩
  let one : Snapshot State ClientInput := ⟨.Handshaking, 1, [first]⟩
  let full : Snapshot State ClientInput := ⟨.Handshaking, 2, [first, second]⟩
  dispatch client ⟨.Handshaking, 0, []⟩ first.event = some (one, []) ∧
  dispatch client one second.event = some (full, []) ∧
  dispatch client full (.configure c) = none ∧
  dispatch client full (.signal .Ready) = some (⟨.Open, 3, []⟩,
    [⟨⟨3, .signal .Ready⟩, [.transport .CancelHandshakeTimer]⟩,
     ⟨first, [.applyConfig a]⟩, ⟨second, [.applyConfig b]⟩])

end ConnectionContract

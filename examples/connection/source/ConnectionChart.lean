import LeanGoFsm.Specialize

namespace ConnectionChart
open LeanGoFsm

inductive Leaf where | Idle | Connecting | Open | Closing | Closed | Handshaking
  deriving DecidableEq, Repr
inductive Node where | Idle | Connecting | Open | Closing | Closed | Connected | Handshaking
  deriving DecidableEq, Repr
inductive Signal where | Connect | Ready | Close | Ack | RestartHandshake
  deriving DecidableEq, Repr
inductive Effect where
  | Dial | Open | BeginClose | Release | CancelHandshakeTimer | ResetHandshake | ArmHandshakeTimer
  deriving DecidableEq, Repr

instance : Fintype Leaf := ⟨[.Idle, .Connecting, .Open, .Closing, .Closed, .Handshaking],
  by intro l; cases l <;> decide⟩
instance : Fintype Node := ⟨[.Idle, .Connecting, .Open, .Closing, .Closed, .Connected, .Handshaking],
  by intro n; cases n <;> decide⟩
instance : Fintype Signal := ⟨[.Connect, .Ready, .Close, .Ack, .RestartHandshake],
  by intro e; cases e <;> decide⟩
instance : Fintype Effect := ⟨[.Dial, .Open, .BeginClose, .Release, .CancelHandshakeTimer,
  .ResetHandshake, .ArmHandshakeTimer], by intro a; cases a <;> decide⟩

def chart : Statechart Leaf Node Signal Effect 0 where
  initial := .Idle
  path
    | .Idle => [.Idle]
    | .Connecting => [.Connecting]
    | .Open => [.Connected, .Open]
    | .Closing => [.Closing]
    | .Closed => [.Closed]
    | .Handshaking => [.Connected, .Handshaking]
  initialLeaf
    | .Idle => .Idle
    | .Connecting => .Connecting
    | .Connected | .Open => .Open
    | .Closing => .Closing
    | .Closed => .Closed
    | .Handshaking => .Handshaking
  slot _ := none
  entry | .Connected => [.Open] | .Handshaking => [.ArmHandshakeTimer] | _ => []
  exitActions | .Connected => [.BeginClose] | .Handshaking => [.CancelHandshakeTimer] | _ => []
  handle
    | .Idle, .Connect => some (.external (.direct .Connecting) [.Dial])
    | .Idle, .Close => some (.external (.direct .Closed) [.Release])
    | .Connecting, .Ready => some (.external (.direct .Connected) [])
    | .Connecting, .Close => some (.external (.direct .Closing) [.BeginClose])
    | .Connected, .RestartHandshake => some (.internal .Handshaking [.ResetHandshake])
    | .Handshaking, .Ready => some (.external (.direct .Open) [])
    | .Connected, .Close => some (.external (.direct .Closing) [])
    | .Closing, .Ack | .Closing, .Close => some (.external (.direct .Closed) [.Release])
    | _, _ => none

theorem wellFormed : chart.WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> decide
  · intro n; cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro n m; cases n <;> cases m <;> decide
  · intro _ _ i; exact Fin.elim0 i

def shortName [Repr T] (x : T) := ((reprStr x).splitOn ".").getLast!

def stateName (s : Statechart.Config Leaf Node 0) := shortName s.1

-- Keep the published constructor order (including the Go zero value) when
-- specializing the old flat connection as a hierarchy.
def table : FlatTable :=
  let flat := chart.table wellFormed stateName shortName shortName
  let ordered := (Fintype.elems (α := Leaf)).map shortName
  {flat with states := ordered.filter flat.states.contains}

def nodes := chart.nodePaths stateName shortName
end ConnectionChart

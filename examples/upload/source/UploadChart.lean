import LeanGoFsm.Specialize

namespace UploadChart
open LeanGoFsm

inductive Leaf where | Idle | Sending | AwaitingAck | Paused | Done | Cancelled
  deriving DecidableEq, Repr
inductive Node where | Live | Idle | Transfer | Sending | AwaitingAck | Paused | Done | Cancelled | Part
  deriving DecidableEq, Repr
inductive Signal where | Begin | Sent | Ack | Timeout | Pause | Resume | Cancel | Ignore
  deriving DecidableEq, Repr
inductive Effect where | SendPart | ArmTimer | CancelTimer | Commit | Abandon
  deriving DecidableEq, Repr

instance : Fintype Leaf := ⟨[.Idle, .Sending, .AwaitingAck, .Paused, .Done, .Cancelled], by intro x; cases x <;> decide⟩
instance : Fintype Node := ⟨[.Live, .Idle, .Transfer, .Sending, .AwaitingAck, .Paused, .Done, .Cancelled, .Part], by intro x; cases x <;> decide⟩
instance : Fintype Signal := ⟨[.Begin, .Sent, .Ack, .Timeout, .Pause, .Resume, .Cancel, .Ignore], by intro x; cases x <;> decide⟩
instance : Fintype Effect := ⟨[.SendPart, .ArmTimer, .CancelTimer, .Commit, .Abandon], by intro x; cases x <;> decide⟩

def chart : Statechart Leaf Node Signal Effect 1 where
  initial := .Idle
  path
    | .Idle => [.Live, .Idle]
    | .Sending => [.Live, .Transfer, .Part, .Sending]
    | .AwaitingAck => [.Live, .Transfer, .Part, .AwaitingAck]
    | .Paused => [.Live, .Paused]
    | .Done => [.Done]
    | .Cancelled => [.Cancelled]
  initialLeaf
    | .Live | .Idle => .Idle
    | .Transfer | .Part | .Sending => .Sending
    | .AwaitingAck => .AwaitingAck
    | .Paused => .Paused
    | .Done => .Done
    | .Cancelled => .Cancelled
  slot | .Transfer => some 0 | _ => none
  historyDepth _ := .deep
  entry | .Sending => [.SendPart] | .AwaitingAck => [.ArmTimer] | _ => []
  exitActions | .AwaitingAck => [.CancelTimer] | _ => []
  handle
    | .Idle, .Begin => some (.external (.direct .Transfer) [])
    | .Sending, .Sent => some (.external (.direct .AwaitingAck) [])
    | .AwaitingAck, .Ack => some (.external (.direct .Done) [.Commit])
    | .AwaitingAck, .Timeout => some (.external (.direct .Sending) [])
    | .Transfer, .Pause => some (.external (.direct .Paused) [])
    | .Paused, .Resume => some (.external (.history .Transfer) [])
    | .Live, .Cancel => some (.external (.direct .Cancelled) [.Abandon])
    | _, _ => none

theorem wellFormed : chart.WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> decide
  · intro n; cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro n m; cases n <;> cases m <;> decide
  · intro n m; cases n <;> cases m <;> decide

abbrev Config := Statechart.Config Leaf Node 1

def shortName [Repr T] (x : T) := ((reprStr x).splitOn ".").getLast!

def stateName (s : Config) : String :=
  shortName s.1 ++ match s.2.get 0 with
    | none => "Fresh"
    | some child => "After" ++ shortName child

def table := chart.table wellFormed stateName shortName shortName

def nodes := chart.nodePaths stateName shortName

end UploadChart

import LeanGoFsm.Specialize

namespace TransferChart
open LeanGoFsm

inductive Leaf where | Paused | Inspect | Sending | AwaitingAck deriving Repr, DecidableEq
inductive Node where | Paused | Transfer | Inspect | Work | Sending | AwaitingAck deriving Repr, DecidableEq
inductive Signal where | Start | Resume | Sent | Pause deriving Repr, DecidableEq
inductive Effect where | OpenTransfer | InspectFile | SendPart | ArmTimer | CancelTimer deriving Repr, DecidableEq

instance : Fintype Leaf := ⟨[.Paused, .Inspect, .Sending, .AwaitingAck], by intro x; cases x <;> decide⟩
instance : Fintype Node := ⟨[.Paused, .Transfer, .Inspect, .Work, .Sending, .AwaitingAck], by intro x; cases x <;> decide⟩
instance : Fintype Signal := ⟨[.Start, .Resume, .Sent, .Pause], by intro x; cases x <;> decide⟩
instance : Fintype Effect := ⟨[.OpenTransfer, .InspectFile, .SendPart, .ArmTimer, .CancelTimer], by intro x; cases x <;> decide⟩

def path : Leaf → List Node
  | .Paused => [.Paused]
  | .Inspect => [.Transfer, .Inspect]
  | .Sending => [.Transfer, .Work, .Sending]
  | .AwaitingAck => [.Transfer, .Work, .AwaitingAck]

def chart (depth : HistoryDepth) : Statechart Leaf Node Signal Effect 1 where
  initial := .Paused
  path := path
  initialLeaf
    | .Paused => .Paused
    | .Inspect => .Inspect
    | .Transfer | .Work | .Sending => .Sending
    | .AwaitingAck => .AwaitingAck
  slot | .Transfer => some 0 | _ => none
  historyDepth _ := depth
  historyDefault | .Transfer => some ⟨.Inspect, by decide⟩ | _ => none
  entry
    | .Transfer => [.OpenTransfer]
    | .Inspect => [.InspectFile]
    | .Sending => [.SendPart]
    | .AwaitingAck => [.ArmTimer]
    | _ => []
  exitActions | .AwaitingAck => [.CancelTimer] | _ => []
  handle
    | .Paused, .Start => some (.external (.direct .Transfer) [])
    | .Paused, .Resume => some (.external (.history .Transfer) [])
    | .Sending, .Sent => some (.external (.direct .AwaitingAck) [])
    | .AwaitingAck, .Pause => some (.external (.direct .Paused) [])
    | _, _ => none

theorem wellFormed (d) : (chart d).WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> cases d <;> decide
  · intro n; cases n <;> cases d <;> decide
  · intro l n; cases l <;> cases n <;> cases d <;> decide
  · intro l n; cases l <;> cases n <;> cases d <;> decide
  · intro n m; cases n <;> cases m <;> cases d <;> decide
  · intro n m; cases n <;> cases m <;> cases d <;> decide

abbrev Config := Statechart.Config Leaf Node 1

def shortName [Repr α] (x : α) := ((reprStr x).splitOn ".").getLast!

def stateName (s : Config) :=
  shortName s.1 ++ match s.2.get 0 with
    | none => "Fresh"
    | some n => "After" ++ shortName n

def table (d) := (chart d).table (wellFormed d) stateName shortName shortName
def nodes (d) := (chart d).nodePaths stateName shortName

end TransferChart

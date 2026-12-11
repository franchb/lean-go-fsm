import LeanGoFsm.Specialize

namespace ProtocolChart
open LeanGoFsm

inductive Leaf where | Open | Cancelled | Quarantine | Audit deriving DecidableEq, Repr
inductive Node where | Session | Open | Cancelled | Quarantine | Audit deriving DecidableEq, Repr
inductive Signal where | Cancel | Guarded | Other | Outer | Unknown | Ping deriving DecidableEq, Repr
inductive Effect where
  | ExitOpen | ExitSession | Cancel | Quarantine | Audit | EnterCancelled | EnterQuarantine | EnterAudit
  deriving DecidableEq, Repr

instance : Fintype Leaf := ⟨[.Open, .Cancelled, .Quarantine, .Audit], by intro x; cases x <;> decide⟩
instance : Fintype Node := ⟨[.Session, .Open, .Cancelled, .Quarantine, .Audit], by intro x; cases x <;> decide⟩
instance : Fintype Signal := ⟨[.Cancel, .Guarded, .Other, .Outer, .Unknown, .Ping], by intro x; cases x <;> decide⟩
instance : Fintype Effect := ⟨[.ExitOpen, .ExitSession, .Cancel, .Quarantine, .Audit, .EnterCancelled,
  .EnterQuarantine, .EnterAudit], by intro x; cases x <;> decide⟩

def chart : Statechart Leaf Node Signal Effect 0 where
  initial := .Open
  path
    | .Open => [.Session, .Open]
    | .Cancelled => [.Cancelled]
    | .Quarantine => [.Quarantine]
    | .Audit => [.Audit]
  initialLeaf | .Session | .Open => .Open | .Cancelled => .Cancelled
              | .Quarantine => .Quarantine | .Audit => .Audit
  slot _ := none
  entry | .Cancelled => [.EnterCancelled] | .Quarantine => [.EnterQuarantine]
        | .Audit => [.EnterAudit] | _ => []
  exitActions | .Open => [.ExitOpen] | .Session => [.ExitSession] | _ => []
  handle node event := match node, event with
    | .Session, .Cancel | .Session, .Guarded =>
      if event == .Cancel then some (.external (.direct .Cancelled) [.Cancel]) else none
    | .Session, .Ping => some (.stay [])
    | _, _ => none
  wildcard := some fun node event =>
    match node, event with
    | .Open, .Cancel | .Open, .Ping | .Open, .Guarded | .Open, .Other =>
      some (.external (.direct .Quarantine) [.Quarantine])
    | .Session, .Other | .Session, .Outer => some (.external (.direct .Audit) [.Audit])
    | _, _ => none

theorem wellFormed : chart.WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> decide
  · intro n; cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro n m; cases n <;> cases m <;> decide
  · intro n m i; exact Fin.elim0 i

def name [Repr α] (x : α) := ((reprStr x).splitOn ".").getLast!
def stateName (s : Statechart.Config Leaf Node 0) := name s.1
def table := chart.table wellFormed stateName name name
def paths := chart.nodePaths stateName name

end ProtocolChart

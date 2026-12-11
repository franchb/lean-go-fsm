import LeanGoFsm.InitialEdges

namespace JobChart
open LeanGoFsm

inductive Leaf where | Idle | Review deriving Repr, DecidableEq
inductive Node where | Idle | Job | Inner | Review deriving Repr, DecidableEq
inductive Signal where | Exit | Fresh | Nested | Direct deriving Repr, DecidableEq
inductive Effect where | EnterJob | Allocate | EnterInner | Prepare | EnterReview deriving Repr, DecidableEq

instance : Fintype Leaf := ⟨[.Idle, .Review], by intro x; cases x <;> decide⟩
instance : Fintype Node := ⟨[.Idle, .Job, .Inner, .Review], by intro x; cases x <;> decide⟩
instance : Fintype Signal := ⟨[.Exit, .Fresh, .Nested, .Direct], by intro x; cases x <;> decide⟩
instance : Fintype Effect := ⟨[.EnterJob, .Allocate, .EnterInner, .Prepare, .EnterReview],
  by intro x; cases x <;> decide⟩

def chart : Statechart Leaf Node Signal Effect 0 where
  initial := .Review
  path | .Idle => [.Idle] | .Review => [.Job, .Inner, .Review]
  initialLeaf | .Idle => .Idle | _ => .Review
  slot _ := none
  entry | .Job => [.EnterJob] | .Inner => [.EnterInner] | .Review => [.EnterReview] | .Idle => []
  exitActions _ := []
  handle
    | .Review, .Exit => some (.external (.direct .Idle) [])
    | .Idle, .Fresh => some (.external (.direct .Job) [])
    | .Idle, .Nested => some (.external (.direct .Inner) [])
    | .Idle, .Direct => some (.external (.direct .Review) [])
    | _, _ => none

theorem wellFormed : chart.WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> decide
  · intro n; cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro n m; cases n <;> cases m <;> decide
  · intro n m i; exact Fin.elim0 i

def defaults : InitialEdges chart where
  child
    | .Job => some (.Inner, [.Allocate])
    | .Inner => some (.Review, [.Prepare])
    | _ => none
  path_eq := by intro n; cases n <;> decide
  initialTarget := .Job
  initial_eq := rfl

def name [Repr α] (x : α) := ((reprStr x).splitOn ".").getLast!
def stateName (s : Statechart.Config Leaf Node 0) := name s.1
def table := defaults.table wellFormed stateName name name
def paths := chart.nodePaths stateName name
end JobChart

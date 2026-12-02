import LeanGoFsm.Statechart

open LeanGoFsm

namespace HierarchyTest
inductive Leaf where | sending | waiting | paused deriving DecidableEq
inductive Node where | active | work | sending | waiting | paused deriving DecidableEq
inductive Event where | next | pause | resume | resumeWork | reset | noop deriving DecidableEq
inductive Action where | enter (n : Node) | leave (n : Node) | effect deriving DecidableEq

def chart : Statechart Leaf Node Event Action 2 where
  initial := .sending
  path
    | .sending => [.active, .work, .sending]
    | .waiting => [.active, .work, .waiting]
    | .paused => [.paused]
  initialLeaf
    | .active | .work | .sending => .sending
    | .waiting => .waiting
    | .paused => .paused
  slot
    | .active => some 0
    | .work => some 1
    | _ => none
  entry n := [.enter n]
  exitActions n := [.leave n]
  handle
    | .sending, .next => some (.external (.direct .waiting) [.effect])
    | .sending, .noop => some (.stay [])
    | .active, .noop => some (.stay [.effect])
    | .active, .pause => some (.external (.direct .paused) [.effect])
    | .paused, .resume => some (.external (.history .active) [])
    | .paused, .resumeWork => some (.external (.history .work) [])
    | .waiting, .reset => some (.external (.direct .waiting) [])
    | _, _ => none

example : chart.WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> decide
  · intro n; cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro n m; cases n <;> cases m <;> decide
  · intro n m; cases n <;> cases m <;> decide

example : chart.start.2 = [.enter .active, .enter .work, .enter .sending] := rfl
example : (chart.step chart.start.1 .next).2 = [.leave .sending, .effect, .enter .waiting] := rfl
example : (chart.step chart.start.1 .noop).2 = [] := rfl
private def waitState := (chart.step chart.start.1 .next).1
example : (chart.step waitState .noop).2 = [.effect] := rfl
example : (chart.step waitState .reset).2 = [.leave .waiting, .enter .waiting] := rfl
example : (chart.step waitState .pause).2 =
    [.leave .waiting, .leave .work, .leave .active, .effect, .enter .paused] := rfl
private def paused := (chart.step waitState .pause).1
-- Active remembers Work, whose default is Sending. Work itself remembers Waiting.
example : (chart.step paused .resume).1.1 = .sending := rfl
example : (chart.step paused .resumeWork).1.1 = .waiting := rfl
example : (chart.step (.paused, History.empty 2) .resumeWork).1.1 = .sending := rfl

end HierarchyTest

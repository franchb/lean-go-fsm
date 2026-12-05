import LeanGoFsm.Statechart

open LeanGoFsm

namespace HierarchyTest
inductive Leaf where | sending | waiting | paused deriving DecidableEq
inductive Node where | active | work | sending | waiting | paused deriving DecidableEq
inductive Event where
  | next | pause | resume | resumeWork | reset | noop
  | restartActive | restartWork | internalSelf | internalOutside
  deriving DecidableEq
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
    | .active, .restartActive => some (.internal .work [.effect])
    | .work, .restartWork => some (.internal .sending [.effect])
    | .work, .internalSelf => some (.internal .work [.effect])
    | .work, .internalOutside => some (.internal .paused [])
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

-- Restarting at Active retains its slot but exits Work and records Waiting.
example : chart.step waitState .restartActive =
    ((.sending, none, some .waiting, ()),
     [.leave .waiting, .leave .work, .effect, .enter .work, .enter .sending]) := rfl
-- Restarting at Work retains both composites, including their saved children.
example : chart.step (.waiting, some .work, some .waiting, ()) .restartWork =
    ((.sending, some .work, some .waiting, ()), [.leave .waiting, .effect, .enter .sending]) := rfl
example : (chart.step waitState .internalSelf).2 =
    [.leave .waiting, .leave .work, .effect, .enter .work, .enter .sending] := rfl
example : (chart.step waitState .internalOutside).2 =
    [.leave .waiting, .leave .work, .leave .active, .enter .paused] := rfl

-- The outer composite saves the leaf, while the inner slot keeps its ordinary shallow policy.
private def deepActive : Statechart Leaf Node Event Action 2 :=
  {chart with
    historyDepth := fun i => if i = 0 then .deep else .shallow
    handle := fun n e => match n, e with
      | .active, .resume => some (.external (.history .active) [])
      | _, _ => chart.handle n e}

example : deepActive.step (.paused, History.empty 2) .resume =
    ((.sending, none, none, ()), [.leave .paused, .enter .active, .enter .work, .enter .sending]) := rfl

example : let saved := (deepActive.step waitState .pause).1
    saved.2 = (some .waiting, some .waiting, ()) ∧
    deepActive.step saved .resume = ((.waiting, saved.2),
      [.leave .paused, .enter .active, .enter .work, .enter .waiting]) := ⟨rfl, rfl⟩

-- A transition that exits and re-enters through history reads the slot it just wrote.
example : deepActive.step waitState .resume = ((.waiting, some .waiting, some .waiting, ()),
    [.leave .waiting, .leave .work, .leave .active, .enter .active, .enter .work, .enter .waiting]) := rfl

end HierarchyTest

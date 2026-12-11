import LeanGoFsm.DSL

-- A parent state owns one child execution while Running.
fsm ChildWork where
  states [Idle, Running, Succeeded, Failed]
  events [Begin, Cancel, Success, Failure, Ignore, Progress]
  actions [StartChild, CancelChild, ParentSucceeded, ParentFailed]
  initial Idle
  transitions {
    Idle on Begin => Running emits [StartChild],
    Succeeded on Begin => Running emits [StartChild],
    Failed on Begin => Running emits [StartChild],
    Running on Cancel => Idle emits [CancelChild],
    Running on Success => Succeeded emits [CancelChild, ParentSucceeded],
    Running on Failure => Failed emits [CancelChild, ParentFailed],
    Running on Progress => Running emits []
  } default stay

namespace ChildWork

/-- High-water mark for this instance, retained across every exit and restore. -/
structure Data where
  attempt : UInt64
  sequence : UInt64
  completed : UInt64
  deriving DecidableEq, Repr

inductive Input where
  | Begin
  | Cancel
  | Success (attempt : UInt64)
  | Failure (attempt : UInt64)
  | Progress (ownerMatches : Bool) (attempt seq completed : UInt64)
  deriving DecidableEq, Repr

def classify (d : Data) : Input → Event
  | .Begin => if d.attempt < 0xffffffffffffffff then .Begin else .Ignore
  | .Cancel => .Cancel
  | .Success id => if id = d.attempt then .Success else .Ignore
  | .Failure id => if id = d.attempt then .Failure else .Ignore
  | .Progress own id seq _ =>
    if own then
      if id = d.attempt then (if d.sequence < seq then .Progress else .Ignore) else .Ignore
    else .Ignore

def enabledInput (s : State) (d : Data) (i : Input) : Bool :=
  enabled s (classify d i)

structure InputResult where
  state : State
  data : Data
  actions : Actions

set_option backward.match.sparseCases false in
def stepInput (s : State) (d : Data) (i : Input) : InputResult :=
  let e := classify d i
  let r := stepResult s e
  let after := if enabled s e then
    match i with
    | .Begin => ⟨d.attempt + 1, 0, 0⟩
    | .Progress _ _ seq completed => { d with sequence := seq, completed }
    | _ => d
  else d
  ⟨r.state, after, r.actions⟩

structure Effect where
  kind : Action
  attempt : UInt64
  deriving DecidableEq

set_option backward.match.sparseCases false in
def bindEffect (_ : State) (before : Data) (_ : Input) (_ : State) (after : Data) (a : Action) : Effect :=
  match a with
  | .StartChild => ⟨a, after.attempt⟩
  | _ => ⟨a, before.attempt⟩

end ChildWork

import Job

namespace JobContract
open LeanGoFsm Job

/-- Independent description of a complete entry. The selected edge follows the owner's
entry and precedes the child's entry. A leaf contributes just its own entry actions. -/
inductive Walk {L N E A k} [DecidableEq N] {c : Statechart L N E A k} (d : InitialEdges c) :
    N → List (List A) → Prop where
  | leaf (atLeaf : d.child n = none) : Walk d n [c.entry n]
  | edge (take : d.child n = some (next, actions)) (below : Walk d next groups) :
      Walk d n ((c.entry n ++ actions) :: groups)

def entryOrder : Prop := ∀ (L N E A : Type) [DecidableEq N] k (c : Statechart L N E A k)
    (d : InitialEdges c) n, ∃ groups, Walk d n groups ∧
    (∀ other, Walk d n other → other = groups) ∧
    let entries := ((c.path (c.initialLeaf n)).takeWhile (· != n)).map c.entry ++ groups
    (∀ keep, d.enter (.direct n) (c.initialLeaf n) keep = (entries.drop keep).flatten) ∧
    (d.initialTarget = n → d.start = ((c.initial, History.empty k), entries.flatten))

def emptyTrace : Prop := ∀ (L N E A : Type) [DecidableEq N] k (c : Statechart L N E A k)
    (d : InitialEdges c), (∀ n next acts, d.child n = some (next, acts) → acts = []) →
    d.start = c.start ∧ ∀ s es, d.runFrom s es = c.runFrom s es

def config : State → Statechart.Config JobChart.Leaf JobChart.Node 0
  | .Idle => (.Idle, ()) | .Review => (.Review, ())

def signal : Event → JobChart.Signal
  | .Fresh => .Fresh | .Nested => .Nested | .Direct => .Direct | .Exit => .Exit

def effect : Action → JobChart.Effect
  | .EnterJob => .EnterJob | .Allocate => .Allocate | .EnterInner => .EnterInner
  | .Prepare => .Prepare | .EnterReview => .EnterReview

def specializedTrace : Prop :=
  (config startResult.state, startResult.actions.toList.map effect) = JobChart.defaults.start ∧
  ∀ s es, (config (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    JobChart.defaults.runFrom (config s) (es.map signal)

end JobContract

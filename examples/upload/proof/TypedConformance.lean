import Upload.Fixtures.Reasons

namespace TypedConformance

open Upload Upload.Fixtures Upload.Fixtures.Reasons

structure Observation where
  guardClass : Class
  accepted : Bool
  reason : RejectionReason
  target : State
  data : Data
  effects : List Effect

def observe (s : State) (d : Data) (i : Input) : Observation :=
  let report := explainInput s d i
  let r := report.result
  ⟨classifyCase s d i, accepts (classifyCase s d i), report.reason,
   r.state, r.data, r.actions.toList.map (bindEffect s d i r.state r.data)⟩

def trace (s : State) (d : Data) : List Input → List Observation
  | [] => []
  | i :: rest =>
    let r := observe s d i
    r :: trace r.target r.data rest

def suite := reasonWitnesses.flatMap (trace initialState initialData)

namespace Contract

/-- The explained suite has 23 steps and witnesses every one of the 14 guard classes. -/
def coverage : Prop :=
  suite.length = 23 ∧ (LeanGoFsm.Fintype.elems (α := Class)).length = 14 ∧
  ∀ k : Class, suite.any (fun r => r.guardClass == k) = true

/-- Each declared rejection has a refused example, including overlapping guards. -/
def reasons : Prop := observableReasons.length = 7 ∧
  observableReasons.all (fun code => suite.any (fun r => !r.accepted && decide (r.reason = code))) = true

/-- The typed observation agrees with ordinary dispatch on every input. -/
def agreement : Prop := ∀ s d i,
  let r := stepInput s d i
  let o := observe s d i
  o.accepted = enabledInput s d i ∧ o.target = r.state ∧ o.data = r.data ∧
  o.reason = rejectionReason s d i ∧ o.effects = r.actions.toList.map (bindEffect s d i r.state r.data)

end Contract

end TypedConformance

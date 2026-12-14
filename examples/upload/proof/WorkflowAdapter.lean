import UploadProofs

namespace WorkflowAdapter

open Upload UploadContract

structure Reply where
  state : State
  data : Data
  reason : RejectionReason

structure Decision where
  snapshot : State × Data
  accepted : Bool
  reply : Reply
  effects : List Effect

def adapt (s : State) (d : Data) (i : Input) : Decision :=
  let report := explainInput s d i
  let r := report.result
  ⟨(r.state,r.data), decide (report.reason = .None), ⟨r.state,r.data,report.reason⟩,
    r.actions.toList.map (bindEffect s d i r.state r.data)⟩

namespace Contract
/-- The adapter's snapshot, decision, reply and effect order agree with
ordinary dispatch, including the exact reason predicate. -/
def agreement : Prop := ∀ s d i,
  let a := adapt s d i
  let r := stepInput s d i
  a.snapshot = (r.state,r.data) ∧ a.accepted = enabledInput s d i ∧
    (a.reply.state,a.reply.data) = a.snapshot ∧ reasonApplies s d i a.reply.reason ∧
    a.effects = emittedEffects s d i

/-- A refused command produces a reply without changing data or emitting work. -/
def refusal : Prop := ∀ s d i, (adapt s d i).accepted = false →
  (adapt s d i).snapshot = (s,d) ∧ (adapt s d i).effects = []
end Contract

end WorkflowAdapter

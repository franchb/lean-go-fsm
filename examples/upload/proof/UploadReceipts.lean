import UploadContract

namespace UploadReceipts
open Upload

structure Receipt where
  input : Input
  version : Nat
  reason : RejectionReason

structure Store where
  state : State
  data : Data
  version : Nat
  receipts : String → Option Receipt
  effects : List Effect

def apply (s : Store) (id : String) (i : Input) : Store × Option Receipt :=
  match s.receipts id with
  | some r => (s, if r.input = i then some r else none)
  | none =>
    let d := explainInput s.state s.data i
    let r : Receipt := ⟨i, s.version + 1, d.reason⟩
    (⟨d.result.state, d.result.data, r.version, fun k => if k = id then some r else s.receipts k,
      s.effects ++ UploadContract.explainedEffects s.state s.data i⟩, some r)

def run (s : Store) : List (String × Input) → Store
  | [] => s
  | (id,i) :: xs => run (apply s id i).1 xs

namespace Contract

def fresh : Prop := ∀ s id i, s.receipts id = none →
  let res := apply s id i
  let step := stepInput s.state s.data i
  res.1.state = step.state ∧ res.1.data = step.data ∧ res.1.version = s.version + 1 ∧
  res.1.effects = s.effects ++ UploadContract.emittedEffects s.state s.data i ∧
  ∀ code, res.1.receipts id = some ⟨i, s.version + 1, code⟩ ↔ UploadContract.reasonApplies s.state s.data i code

def stable : Prop := ∀ s id i later, s.receipts id = none →
  let after := run (apply s id i).1 later
  apply after id i = (after, some ⟨i, s.version + 1, rejectionReason s.state s.data i⟩) ∧
  ∀ other, other ≠ i → apply after id other = (after, none)

end Contract
end UploadReceipts

import Deploy

namespace WorkflowMessages

structure Message where
  key : String
  receiver : String
  predecessor : Option String
  event : Deploy.Event

structure Inbox where
  run : String
  state : Deploy.State
  sent : String → Option Message
  admitted : List String
  applied : List String
  effects : List Deploy.Action

def ready (s : Inbox) (m : Message) : Prop :=
  m.receiver = s.run ∧ m.key ∈ s.admitted ∧ m.key ∉ s.applied ∧
  (m.predecessor = none ∨ ∃ k ∈ s.applied, m.predecessor = some k)

instance (s : Inbox) (m : Message) : Decidable (ready s m) := by
  unfold ready
  infer_instance

def consume (s : Inbox) (key : String) : Inbox :=
  match s.sent key with
  | none => s
  | some m =>
    if key = m.key ∧ ready s m then
      let r := Deploy.step s.state m.event
      {s with state := r.1, applied := s.applied ++ [key], effects := s.effects ++ r.2}
    else s

def run (s : Inbox) (keys : List String) := keys.foldl consume s

namespace Contract

def causal : Prop := ∀ s k, consume s k ≠ s →
  ∃ m, s.sent k = some m ∧ k = m.key ∧ m.receiver = s.run ∧
    k ∈ s.admitted ∧ k ∉ s.applied ∧ (∀ p, m.predecessor = some p → p ∈ s.applied) ∧
    (consume s k).applied = s.applied ++ [k] ∧
    (consume s k).effects = s.effects ++ (Deploy.step s.state m.event).2

def once : Prop := ∀ s k later, consume s k ≠ s →
  let after := run (consume s k) later
  consume after k = after

end Contract
end WorkflowMessages

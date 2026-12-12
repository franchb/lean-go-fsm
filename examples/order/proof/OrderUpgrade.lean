import OrderOutcomes

namespace OrderUpgrade
open OrderOutcomes

structure Timer where
  owner : String
  activation : Nat
  name : String
  generation : Nat
  due : Nat
  deriving DecidableEq

structure Live where
  box : Mailbox
  timers : List Timer
  delivered : List Timer
  cents : Nat

structure Saved where
  control : Order.State × Nat
  version : Nat
  queue : List Command
  receipts : List Receipt
  intents : List (Nat × Order.Action)
  armed : List Timer
  fired : List Timer

def upgrade (s : Live) : Saved :=
  ⟨(s.box.state, s.cents), s.box.version, s.box.pending, s.box.receipts, s.box.intents,
    s.timers, s.delivered⟩

def restore (s : Saved) : Live :=
  ⟨⟨s.control.1, s.version, s.queue, s.receipts, s.intents⟩, s.armed, s.fired, s.control.2⟩

inductive Operation where
  | command (saveOK : Bool)
  | expire (token : Timer) (now : Nat)

/-- The list is ordered by due tick and then arm generation. -/
def advance (s : Live) : Operation → Live
  | .command ok => {s with box := consume s.box ok}
  | .expire token now =>
    match s.timers with
    | [] => s
    | t :: ts => if token = t ∧ t.due ≤ now then
        {s with timers := ts, delivered := s.delivered ++ [t]} else s

def resume (s : Saved) : List Operation → Saved
  | [] => s
  | op :: ops => resume (upgrade (advance (restore s) op)) ops

namespace Contract

def continuation : Prop := ∀ s ops,
  restore (resume (upgrade s) ops) = List.foldl advance s ops

def firstDue : Prop := ∀ s t ts now, s.timers = t :: ts → t.due ≤ now →
  let next := restore (resume (upgrade s) [.expire t now])
  next.box = s.box ∧ next.timers = ts ∧ next.delivered = s.delivered ++ [t]

end Contract
end OrderUpgrade

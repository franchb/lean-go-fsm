import OrderUpgrade
import LeanGoFsm.Migration

namespace OrderCompatibility
open OrderUpgrade LeanGoFsm.Migration

/-- A normalized observation includes every pending and completed command,
ordered effect identities and both live and consumed timer tokens. -/
structure View where
  version : Nat
  pending : List OrderOutcomes.Command
  receipts : List OrderOutcomes.Receipt
  intents : List (Nat × Order.Action)
  timers : List Timer
  fired : List Timer

def view (s : Live) : View :=
  ⟨s.box.version, s.box.pending, s.box.receipts, s.box.intents, s.timers, s.delivered⟩

def related (o : Live) (n : Saved) := restore n = o

def oldStep (s : Live) (op : Operation) : Live × Observation View :=
  let t := advance s op
  (t, ⟨true, [view t]⟩)

def newStep (s : Saved) (op : Operation) : Saved × Observation View :=
  let t := resume s [op]
  (t, ⟨true, [⟨t.version,t.queue,t.receipts,t.intents,t.armed,t.fired⟩]⟩)

namespace Contract
def migration : Prop := LeanGoFsm.Migration.Contract oldStep newStep (fun _ => True) upgrade related

def history : Prop := ∀ s ops,
  let before := run oldStep s ops
  let after := run newStep (upgrade s) ops
  related before.1 after.1 ∧ before.2 = after.2
end Contract
end OrderCompatibility

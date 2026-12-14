import WorkflowAdapter

namespace TypedRaces

open Upload UploadContract

structure Run where
  state : State
  data : Data
  effects : List Effect
  receipts : Nat → Option (Input × RejectionReason)

def send (r : Run) (id : Nat) (i : Input) : Run × Option RejectionReason :=
  match r.receipts id with
  | some (prior,reason) => (r, if prior = i then some reason else none)
  | none =>
    let a := WorkflowAdapter.adapt r.state r.data i
    (⟨a.snapshot.1, a.snapshot.2, r.effects ++ a.effects,
      fun k => if k = id then some (i,a.reply.reason) else r.receipts k⟩, some a.reply.reason)

abbrev Outcome := State × Data × List Effect × Option RejectionReason × Option RejectionReason

def race (r : Run) (a b : Input) (rightFirst : Bool) : Outcome :=
  let (s,one) := if rightFirst then send r 1 b else send r 0 a
  let (t,two) := if rightFirst then send s 0 a else send s 1 b
  (t.state,t.data,t.effects,if rightFirst then two else one,if rightFirst then one else two)

def serialResult (r : Run) (a b : Input) (reverse : Bool) : Outcome :=
  let x := stepInput r.state r.data a
  let y := stepInput x.state x.data b
  let first := some (rejectionReason r.state r.data a)
  let last := some (rejectionReason x.state x.data b)
  (y.state, y.data, (r.effects ++ emittedEffects r.state r.data a) ++ emittedEffects x.state x.data b,
   if reverse then last else first, if reverse then first else last)

namespace Contract
/-- Restoring the committed mailbox and resending its ID returns the exact
first result with no additional state change or emitted effects. -/
def retry : Prop := ∀ (r : Run) id i, r.receipts id = none →
  let first := send r id i
  send first.1 id i = first

/-- Reusing the ID with a different payload never dispatches it. -/
def conflict : Prop := ∀ (r : Run) id a b, r.receipts id = none → a ≠ b →
  let first := send r id a
  send first.1 id b = (first.1,none)

/-- Either serialized lock order preserves caller-specific reasons,
typed data, final control state and the cumulative ordered effect log. -/
def serial : Prop := ∀ (r : Run) a b order, r.receipts 0 = none → r.receipts 1 = none →
  race r a b order = if order then serialResult r b a true else serialResult r a b false
end Contract

end TypedRaces

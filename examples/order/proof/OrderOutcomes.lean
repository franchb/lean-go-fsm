import Order

namespace OrderOutcomes

structure Command where
  id : String
  event : Order.Event
  sequence : Nat

structure Receipt where
  command : Command
  version : Nat
  accepted : Bool

/-- One instance of the durable order store. Intents are in emission order. -/
structure Mailbox where
  state : Order.State
  version : Nat
  pending : List Command
  receipts : List Receipt
  intents : List (Nat × Order.Action)

def lookup (box : Mailbox) (id : String) : Option Receipt :=
  box.receipts.find? (fun r => r.command.id == id)

/-- Retry returns the original committed receipt for the same event. Fresh
commands are appended after the current FIFO tail. -/
def admit (box : Mailbox) (id : String) (event : Order.Event) : Mailbox × Option Receipt :=
  match lookup box id with
  | some r => (box, if r.command.event == event then some r else none)
  | none =>
    if id == "" || box.pending.any (fun c => c.id == id) then (box, none)
    else
      let c := ⟨id, event, box.receipts.length + box.pending.length + 1⟩
      ({box with pending := box.pending ++ [c]}, none)

def consume (box : Mailbox) (saveOK : Bool) : Mailbox :=
  match box.pending with
  | [] => box
  | c :: rest =>
    if saveOK then
      let result := Order.stepResult box.state c.event
      let v := box.version + 1
      let receipt := ⟨c, v, Order.enabled box.state c.event⟩
      ⟨result.state, v, rest, box.receipts ++ [receipt],
        box.intents ++ result.actions.toList.map (v, ·)⟩
    else box

inductive Operation where
  | admit (id : String) (event : Order.Event)
  | consume (saveOK : Bool)

def run (box : Mailbox) : List Operation → Mailbox
  | [] => box
  | .admit id event :: ops => run (admit box id event).1 ops
  | .consume saveOK :: ops => run (consume box saveOK) ops

namespace Contract

/-- Polling a newly consumed ID returns its admission, its one new version
and the decision in the state immediately before dispatch. -/
def storedDecision : Prop := ∀ box c rest, box.pending = c :: rest → lookup box c.id = none →
  let after := consume box true
  lookup after c.id = some ⟨c, box.version + 1, Order.enabled box.state c.event⟩ ∧
    after.version = box.version + 1

/-- Both accepted and refused commands advance the FIFO once, persist the
actual order successor, and append one receipt and the actions in emission order. -/
def savedStep : Prop := ∀ box c rest, box.pending = c :: rest →
  let after := consume box true
  let expected := Order.step box.state c.event
  after.pending = rest ∧ after.state = expected.1 ∧
    after.receipts = box.receipts ++ [⟨c, box.version + 1, Order.enabled box.state c.event⟩] ∧
    after.intents = box.intents ++ expected.2.map (box.version + 1, ·)

/-- Later admissions and saves preserve the first receipt. Repeating the
same command then returns it without another transition or effect. -/
def firstDecision : Prop := ∀ box id r, lookup box id = some r → ∀ ops,
  let after := run box ops
  lookup after id = some r ∧ admit after id r.command.event = (after, some r)

/-- On a failed transaction the full persisted mailbox is recoverable,
including the pending head, earlier decisions and intents. -/
def failedSave : Prop := ∀ box, consume box false = box

end Contract
end OrderOutcomes

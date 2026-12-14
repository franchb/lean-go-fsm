import SagaProofs

namespace Cancellation

inductive Mode where
  | running (confirmed : List String)
  | waiting (confirmed : List String) (key undo : String)
  | reversing (r : Saga.Rollback)

inductive Input where
  | forward (undo : String)
  | result (key : String) (success : Bool)
  | ack (undo : String)

def cancel (confirmed : List String) (flight : Option (String × String)) : Mode :=
  match flight with
  | none => .reversing (Saga.fail confirmed)
  | some (key, undo) => .waiting confirmed key undo

def step (s : Mode) (i : Input) : Mode :=
  match s, i with
  | .running done, .forward undo => .running (done ++ [undo])
  | .waiting done key undo, .result id success =>
    if id = key then .reversing (Saga.fail (if success then done ++ [undo] else done)) else s
  | .reversing r, .ack key => .reversing (Saga.ack r key)
  | _, _ => s

def stopped : Mode → Prop
  | .running _ => False
  | _ => True

namespace Contract

/-- After cancellation every finite suffix stays outside forward mode.
An attempted forward step at that point is a no-op. -/
def sealed : Prop := ∀ done flight (events : List Input) undo,
  let s := events.foldl step (cancel done flight)
  stopped s ∧ step s (.forward undo) = s

/-- The matching final result adds its undo exactly on success. -/
def settlement : Prop := ∀ done key undo success,
  step (cancel done (some (key, undo))) (.result key success) =
    .reversing ⟨[], (if success then [undo] else []) ++ done.reverse⟩

/-- Any sequence of acknowledgements preserves reverse confirmation order. -/
def reverseOrder : Prop := ∀ done (keys : List String),
  ∃ r, keys.foldl (fun s k => step s (.ack k)) (cancel done none) = .reversing r ∧
       r.done ++ r.pending = done.reverse

/-- A different result cannot release the outstanding operation. -/
def stale : Prop := ∀ done key undo other ok, other ≠ key →
  step (cancel done (some (key,undo))) (.result other ok) = .waiting done key undo

end Contract

end Cancellation

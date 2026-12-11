import Std

namespace DurableAdmission

/-- Per-instance command identity and its stable payload encoding. -/
structure Command where
  id : String
  input : String
  sequence : Nat
  deriving DecidableEq

structure Receipt where
  command : Command
  version : Nat

structure Mailbox where
  snapshot : Nat × String
  pending : List Command := []
  committed : List Receipt := []
  intents : List (Nat × String) := []

def Mailbox.commands (b : Mailbox) := b.committed.map Receipt.command ++ b.pending
def Mailbox.ids (b : Mailbox) := b.commands.map Command.id

inductive Status where
  | pending (sequence : Nat)
  | committed (sequence version : Nat)
  | conflict | invalidID
  deriving DecidableEq

def Mailbox.find (b : Mailbox) (id : String) : Option (Command × Status) :=
  match b.committed.find? (fun r => r.command.id == id) with
  | some r => some (r.command, .committed r.command.sequence r.version)
  | none => (b.pending.find? (fun c => c.id == id)).map fun c => (c, .pending c.sequence)

def admit (b : Mailbox) (id input : String) : Mailbox × Status :=
  if id = "" then (b, .invalidID) else
  match b.find id with
  | some (old, status) => (b, if old.input = input then status else .conflict)
  | none =>
    let seq := b.commands.length + 1
    ({b with pending := b.pending ++ [⟨id, input, seq⟩]}, .pending seq)

abbrev Dispatch := String → String → String × List String

/-- A single transaction publishes every observed value or its previous value. -/
def consume (b : Mailbox) (dispatch : Dispatch) (commitOK : Bool) : Mailbox :=
  match b.pending with
  | [] => b
  | head :: rest =>
    if commitOK then
      let (next, effects) := dispatch b.snapshot.2 head.input
      let version := b.snapshot.1 + 1
      ⟨(version, next), rest, b.committed ++ [⟨head, version⟩],
        b.intents ++ effects.map (version, ·)⟩
    else b

inductive Operation where
  | admit (id input : String)
  | consume (ok : Bool)

def run (step : Dispatch) (b : Mailbox) : List Operation → Mailbox
  | [] => b
  | .admit id input :: rest => run step (admit b id input).1 rest
  | .consume ok :: rest => run step (consume b step ok) rest

/-- Restore reopens the complete persisted mailbox for this instance. -/
abbrev Store := String → Mailbox

def transact (store : Store) (owner : String) (f : Mailbox → Mailbox) : Store :=
  fun key => if key = owner then f (store key) else store key

namespace Contract

def uniqueOutcomes : Prop := ∀ step (b : Mailbox), b.ids.Nodup → ∀ ops id,
  let after := run step b ops
  id ∈ after.ids →
    (after.pending.map Command.id).count id + (after.committed.map (fun r => r.command.id)).count id = 1

/-- Future admissions append and head consumption keeps every earlier identity in place. -/
def identitiesPersist : Prop := ∀ step b ops,
  b.commands <+: (run step b ops).commands

def retryIdentity : Prop := ∀ (b : Mailbox) id (c : Command) status, id ≠ "" → b.find id = some (c, status) →
  (admit b id c.input = (b, status)) ∧ (∀ other, other ≠ c.input → admit b id other = (b, .conflict))

def firstAdmission : Prop := ∀ (b : Mailbox) id input, id ≠ "" → b.find id = none →
  let n := b.commands.length + 1
  let c : Command := ⟨id, input, n⟩
  admit b id input = ({b with pending := b.pending ++ [c]}, .pending n) ∧
    (admit b id input).1.find id = some (c, .pending n)

def headCommit : Prop := ∀ b step head tail, b.pending = head :: tail →
  let after := consume b step true
  let next := step b.snapshot.2 head.input
  let version := b.snapshot.1 + 1
  after.pending = tail ∧ after.committed = b.committed ++ [⟨head, version⟩] ∧
    after.snapshot = (version, next.1) ∧ after.intents = b.intents ++ next.2.map (version, ·) ∧
    after.commands = b.commands

def failedRestore : Prop := ∀ (store : Store) owner step,
  transact store owner (fun b => consume b step false) = store

def instanceIsolation : Prop := ∀ (store : Store) owner f other, other ≠ owner →
  transact store owner f other = store other

end Contract
end DurableAdmission

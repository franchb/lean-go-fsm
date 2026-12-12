import Connection

namespace Portable

structure Command where
  id : String
  input : String

structure Decision where
  snapshot : String
  accepted : Bool
  reason : String
  effects : List String

abbrev Step := String → String → Decision

structure Row where
  snapshot : String
  version : Nat
  pending : List Command
  receipts : List (Command × Nat × Bool × String)
  intents : List (Nat × String)

def commit (s : Row) (c : Command) (tail : List Command) (d : Decision) : Row :=
  let v := s.version + 1
  ⟨d.snapshot, v, tail, s.receipts ++ [(c, v, d.accepted, d.reason)],
    s.intents ++ d.effects.map (v, ·)⟩

abbrev Store := String → Row

/-- Immediate transaction and row lock differ in how a writer is selected.
The selected writer reads the FIFO inside the transaction. -/
def immediate (step : Step) (rows : Store) (id : String) (save : Bool) : Store :=
  fun k =>
    if k = id ∧ save = true then
      match (rows k).pending with
      | [] => rows k
      | c :: tail => commit (rows k) c tail (step (rows k).snapshot c.input)
    else rows k

def locked (step : Step) (rows : Store) (id : String) (owns save : Bool) : Store :=
  let s := rows id
  match s.pending with
  | [] => rows
  | c :: tail =>
    if owns && save then
      let d := step s.snapshot c.input
      fun k => if k = id then commit s c tail d else rows k
    else rows

structure Lease where
  key : Nat × Nat
  token : Nat
  expires : Nat

def ack (head : Lease) (key : Nat × Nat) (token now : Nat) (tail : List Lease) :=
  if key = head.key ∧ token = head.token ∧ now < head.expires then tail else head :: tail

namespace Contract
def agreement : Prop := ∀ step rows id save,
  locked step rows id true save = immediate step rows id save

def fifo : Prop := ∀ step rows id c tail, (rows id : Row).pending = c :: tail →
  let s := rows id
  let d := step s.snapshot c.input
  let v := s.version + 1
  let next := locked step rows id true true
  next id = ⟨d.snapshot, v, tail, s.receipts ++ [(c,v,d.accepted,d.reason)],
    s.intents ++ d.effects.map (v, ·)⟩ ∧ ∀ k, k ≠ id → next k = rows k

def rollback : Prop := ∀ step rows id owns save, (owns && save) = false →
  locked step rows id owns save = rows ∧ immediate step rows id false = rows

def live : Prop := ∀ head key token now tail,
  ack head key token now tail = tail ↔
    key = head.key ∧ token = head.token ∧ now < head.expires
end Contract
end Portable

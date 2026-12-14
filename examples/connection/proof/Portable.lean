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

/-- A block is separate from the durable application row. One command ID
per run identifies the pending head that needs intervention. -/
structure Queue where
  rows : Store
  blocked : String → Option String

def eligible (q : Queue) (id : String) : Bool :=
  (q.blocked id).isNone && !(q.rows id).pending.isEmpty

/-- None represents a permanent failure before a decision. A transient
failure rolls back as in locked with save = false. -/
def attempt (q : Queue) (id : String) (handler : Option Step) : Queue :=
  if (q.blocked id).isSome then q else
  match (q.rows id).pending with
  | [] => q
  | c :: _ =>
    match handler with
    | none => {q with blocked := fun k => if k = id then some c.id else q.blocked k}
    | some step => {q with rows := locked step q.rows id true true}

/-- Candidates are in worker selection order. -/
def consume (q : Queue) (candidates : List String) (handler : Option Step) : Queue :=
  match candidates.find? (eligible q) with
  | none => q
  | some id => attempt q id handler

def retry (q : Queue) (id cmd : String) : Queue :=
  if q.blocked id = some cmd then
    {q with blocked := fun k => if k = id then none else q.blocked k}
  else q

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

/-- A permanent failure preserves every snapshot, version, receipt, pending
command and effect. Only the failed run acquires a block on its head. -/
def isolation : Prop := ∀ (q : Queue) id c tail, q.blocked id = none →
  (q.rows id : Row).pending = c :: tail →
  let failed := consume q [id] none
  failed.rows = q.rows ∧ failed.blocked id = some c.id ∧
    ∀ k, k ≠ id → failed.blocked k = q.blocked k

/-- Even direct selection cannot overtake a blocked command. A retry naming
a different command cannot unblock the run. -/
def noOvertake : Prop := ∀ (q : Queue) id cmd, q.blocked id = some cmd →
  (∀ handler, attempt q id handler = q) ∧
  (∀ other, other ≠ cmd → retry q id other = q)

/-- A blocked candidate does not prevent the next ready run from committing
the ordinary FIFO step, regardless of the remaining candidates. -/
def bypass : Prop := ∀ (q : Queue) id cmd next step rest, q.blocked id = some cmd →
  q.blocked next = none → (q.rows next : Row).pending ≠ [] →
  let after := consume q (id :: next :: rest) (some step)
  after.rows = immediate step q.rows next true ∧ after.blocked = q.blocked ∧
    after.rows id = q.rows id

/-- Repair and retry restore the original queue exactly. The next successful
dispatch agrees with a single ordinary commit of the original head. -/
def recovery : Prop := ∀ (q : Queue) id c tail step, q.blocked id = none →
  (q.rows id : Row).pending = c :: tail →
  let resumed := retry (consume q [id] none) id c.id
  let after := consume resumed [id] (some step)
  resumed = q ∧ after.rows = immediate step q.rows id true ∧
    (after.rows id).pending = tail ∧ (after.rows id).version = (q.rows id).version + 1

end Contract
end Portable

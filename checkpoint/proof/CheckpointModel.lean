import SourceCheckpoint

namespace CheckpointModel
open SourceCheckpoint

/-- The application supplies every occurrence after the saved position in
source order. Positions need not be consecutive. Payloads do not identify a row. -/
structure Occurrence where
  position : UInt64
  id : UInt64
  deriving DecidableEq, Repr

structure Token where
  generation : UInt64
  occ : Occurrence
  attempt : UInt64
  deriving DecidableEq, Repr

inductive Status where
  | idle | pending | confirmed | failed
  deriving DecidableEq, Repr

structure Slot where
  occ : Occurrence
  attempt : UInt64
  status : Status
  deriving DecidableEq, Repr

inductive Receipt where
  | confirmed | timeout | failed
  deriving DecidableEq, Repr

inductive Save where
  | saved | unknown | failed
  deriving DecidableEq, Repr

inductive Event where
  | batch (rows : List Occurrence)
  | submit (occ : Occurrence) (attempt : UInt64)
  | receipt (token : Token) (result : Receipt)
  | save (whole : Bool) (result : Save)
  | readback (position : UInt64)
  | restart (position : UInt64)
  deriving Repr

structure State where
  generation : UInt64
  saved : UInt64
  highWater : UInt64
  slots : List Slot
  active : Nat
  unknown : Option UInt64
  deriving Repr

def initial (generation saved : UInt64) : State :=
  ⟨generation, saved, 0, [], 0, none⟩

def batch (s : State) := s.slots.take s.active

def ordered : UInt64 → List Occurrence → Bool
  | _, [] => true
  | prev, row :: rows => decide (prev < row.position) && ordered row.position rows

def fresh (row : Occurrence) : Slot := ⟨row, 0, .idle⟩

/-- Keep the hidden tail on a shorter retry. The first mismatch discards
the entire suffix, even if a later row matches again. -/
def align : List Slot → List Occurrence → List Slot
  | old, [] => old
  | x :: xs, y :: ys =>
    if x.occ = y then x :: align xs ys else (y :: ys).map fresh
  | [], rows => rows.map fresh

def ready (x : Slot) : Bool := decide (x.status = .confirmed)

def scanAll (f : Frontier) (xs : List Slot) : Frontier :=
  xs.foldl (fun acc x => scan acc x.occ.position (ready x)) f

def propose (s : State) (whole : Bool) : UInt64 :=
  if s.unknown.isSome then s.saved
  else choose s.saved (scanAll ⟨s.saved, false⟩ (batch s)) whole

def consume (s : State) (p : UInt64) : State :=
  let n := ((batch s).takeWhile (fun x => decide (x.occ.position ≤ p))).length
  { s with saved := p, slots := s.slots.drop n, active := s.active - n, unknown := none }

/-- A read is authoritative only after the outstanding write has settled.
A restart loses all tentative evidence. Attempt numbers must never be reused. -/
def resolve (s : State) (p : UInt64) (restart : Bool) : State :=
  if s.saved = p ∨ (s.saved < p ∧ s.unknown = some p) then
    if restart then { s with saved := p, slots := [], active := 0, unknown := none }
    else if s.saved = p then { s with unknown := none }
    else consume s p
  else s

def canSubmit (s : State) (row : Occurrence) (a : UInt64) : Prop :=
  s.unknown = none ∧ s.highWater < a ∧ a = s.highWater + 1 ∧
  (batch s).any (fun x => decide (x.occ = row ∧ (x.status = .idle ∨ x.status = .failed)))

instance (s : State) (row : Occurrence) (a : UInt64) : Decidable (canSubmit s row a) := by
  unfold canSubmit
  infer_instance

def waiting (t : Token) : Slot := ⟨t.occ, t.attempt, .pending⟩

/-- Invalid inputs have no effect. A save serializes proposal, write and
reply. An unknown reply freezes the reader until readback or restart. -/
def step (s : State) : Event → State
  | .batch rows =>
    if s.unknown = none ∧ ordered s.saved rows then
      { s with slots := align s.slots rows, active := rows.length }
    else s
  | .submit row a =>
    if canSubmit s row a then
      { s with highWater := a, slots := s.slots.map fun x =>
        if x.occ = row then ⟨row, a, .pending⟩ else x }
    else s
  | .receipt t result =>
    if s.unknown = none ∧ s.generation = t.generation ∧ result ≠ .timeout then
      let status := if result = .confirmed then Status.confirmed else Status.failed
      { s with slots := s.slots.map fun x =>
        if x = waiting t then { x with status } else x }
    else s
  | .save whole result =>
    let p := propose s whole
    if s.saved < p then
      match result with
      | .saved => consume s p
      | .unknown => { s with unknown := some p }
      | .failed => s
    else s
  | .readback p => resolve s p false
  | .restart p => resolve s p true

def run (s : State) (events : List Event) : State := events.foldl step s

/-- The logical operation does not include the delivery attempt. -/
abbrev Operation := String × UInt64 × Occurrence
def opKey (stream : String) (t : Token) : Operation := (stream, t.generation, t.occ)

structure Request where
  workflow : String
  name : String
  input : List UInt8
  deriving DecidableEq

structure Record where
  key : Operation
  request : Request
  committed : Bool

def confirms (stream : String) (expected : Occurrence → Request) (t : Token)
    (record : Option Record) : Bool :=
  match record with
  | none => false
  | some r => r.committed && decide (r.key = opKey stream t) && decide (r.request = expected t.occ)

/-- Only a successful authoritative check can supply a confirmation.
All other events use the existing reader semantics. -/
def reconcile (stream : String) (expected : Occurrence → Request) :
    Event × Option Record → Event
  | (.receipt t .confirmed, record) =>
    if confirms stream expected t record then .receipt t .confirmed else .receipt t .timeout
  | (e, _) => e

/-- A serialized executor slot retains its first decision and plan. A retry
of the same input gets that decision. A conflict gets no decision. -/
structure Decision where
  request : Request
  reply : List UInt8
  plan : List String

def submitCommand (slot : Option Decision) (proposal : Decision) :
    Option Decision × Option Decision × List String :=
  match slot with
  | none => (some proposal, some proposal, proposal.plan)
  | some d => (slot, if proposal.request = d.request then some d else none, [])

/-- A cursor row for one stream generation. A successful claim increments
the owner independently of the source generation. The version includes
both the saved position and the attempt counter. -/
structure CursorRow where
  epoch : Nat
  cursor : Nat
  issued : Nat
  deriving DecidableEq

inductive CursorChange where
  | reserve
  | advance (position : Nat)

inductive Statement where
  | claim
  | update (seen : CursorRow) (change : CursorChange)

/-- Each statement is atomic. A lost reply can hide a completed statement,
but does not change how it is ordered with respect to the next claim. -/
def writeRow (s : CursorRow) : Statement → CursorRow
  | .claim => if s.epoch < 2^63-1 then {s with epoch := s.epoch+1} else s
  | .update seen change =>
    if seen ≠ s then s else
    match change with
    | .reserve => if s.issued < 2^64-1 then {s with issued := s.issued+1} else s
    | .advance p => if s.cursor < p then {s with cursor := p} else s

/-- Serialized operation slots. The adapter supplies the actual command
evaluation and the state and revision it read in that transaction. -/
structure MachineImage where
  control : String
  revision : Nat

structure FinalRejection where
  request : Request
  observed : MachineImage
  reason : String

abbrev FinalPolicy := Option (FinalRejection → Bool)

def authorized : FinalPolicy → FinalRejection → Bool
  | none, _ => false
  | some allow, r => allow r && decide (r.reason ≠ "")

/-- The decision owns a new revision. A rejection only records the
observation under which the disabled command was rejected. -/
inductive Terminal where
  | committed (decision : Decision) (after : MachineImage)
  | rejected (refusal : FinalRejection)

def Terminal.request : Terminal → Request
  | .committed d _ => d.request
  | .rejected r => r.request

inductive Evaluation where
  | handled (target : String) (reply : List UInt8) (actions plan : List String)
  | disabled (reason : String)
  | unresolved

structure CommandAttempt where
  request : Request
  observed : MachineImage
  evaluation : Evaluation
  written : Bool

structure CommandUpdate where
  slot : Option Terminal
  reply : Option Terminal
  after : MachineImage
  actions : List String
  plan : List String

/-- One operation, serialized with its workflow. Written denotes the actual
atomic storage outcome. A lost reply is modeled separately at lookup.
Look up the slot before considering a new evaluation. -/
def submitTerminal (policy : FinalPolicy) (slot : Option Terminal) (a : CommandAttempt) :
    CommandUpdate :=
  match slot with
  | some t =>
    ⟨some t, if a.request = t.request then some t else none, a.observed, [], []⟩
  | none =>
    let unchanged : CommandUpdate := ⟨none, none, a.observed, [], []⟩
    if a.written then
      match a.evaluation with
      | .handled target reply actions plan =>
        let next : MachineImage := ⟨target, a.observed.revision + 1⟩
        let t := Terminal.committed ⟨a.request, reply, plan⟩ next
        ⟨some t, some t, next, actions, plan⟩
      | .disabled reason =>
        let r : FinalRejection := ⟨a.request, a.observed, reason⟩
        if authorized policy r then
          ⟨some (.rejected r), some (.rejected r), a.observed, [], []⟩
        else unchanged
      | .unresolved => unchanged
    else unchanged

/-- The ledger is the immutable terminal outcome for each operation.
Verified means an authoritative read after durability, including on
takeover. Earlier missing or uncertain observations reveal no outcome. -/
abbrev Ledger := Operation → Option Terminal

inductive Lookup where
  | verified (key : Operation)
  | missing | uncertain | failed

/-- Project only the evidence needed by the existing prefix proof.
The bit here marks durability and admissibility of the terminal outcome. -/
def terminalRecord (policy : FinalPolicy) (ledger : Ledger) : Lookup → Option Record
  | .verified key => (ledger key).map fun t =>
    let eligible := match t with
      | .committed _ _ => true
      | .rejected r => authorized policy r
    ⟨key, t.request, eligible⟩
  | _ => none

def projectLookup (policy : FinalPolicy) (ledger : Ledger) (entry : Event × Lookup) :
    Event × Option Record :=
  (entry.1, terminalRecord policy ledger entry.2)

end CheckpointModel

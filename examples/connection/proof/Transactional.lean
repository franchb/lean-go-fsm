import Connection

namespace Transactional
open Connection

structure Pending where
  id : String
  event : Event

structure Receipt where
  command : Pending
  version : Nat
  accepted : Bool

structure Row where
  state : State
  version : Nat
  fifo : List Pending
  receipts : List Receipt
  intents : List (Nat × Action)

/-- Reference immediate transaction. Only the FIFO head is eligible. -/
def sqlite (s : Row) : Row :=
  match s.fifo with
  | [] => s
  | c :: tail =>
    let r := step s.state c.event
    let v := s.version+1
    ⟨r.1, v, tail, s.receipts ++ [⟨c,v,enabled s.state c.event⟩], s.intents ++ r.2.map (v, ·)⟩

/-- One successful instance lock exposes its oldest command. Skipped and
rolled-back attempts leave every persisted row unchanged. -/
def postgres (rows : String → Row) (id : String) (locked save : Bool) : String → Row :=
  let s := rows id
  match s.fifo with
  | [] => rows
  | c :: tail =>
    if locked && save then
      let d := stepResult s.state c.event
      let v := s.version + 1
      let receipt := ⟨c, v, enabled s.state c.event⟩
      let next : Row := ⟨d.state, v, tail, s.receipts ++ [receipt],
        s.intents ++ d.actions.toList.map (v, ·)⟩
      fun k => if k = id then next else rows k
    else rows

structure Lease where
  token : Nat
  expires : Nat

def acknowledge (lease : Lease) (token now : Nat) (pending : List Action) :=
  if token = lease.token ∧ now < lease.expires then pending.tail else pending

namespace Contract

def refines : Prop := ∀ rows id k, postgres rows id true true k =
  if k = id then sqlite (rows id) else rows k

def rollback : Prop := ∀ rows id locked save, (locked && save) = false →
  postgres rows id locked save = rows

def lease : Prop := ∀ l token now a rest,
  acknowledge l token now (a::rest) = rest ↔ token = l.token ∧ now < l.expires

end Contract
end Transactional

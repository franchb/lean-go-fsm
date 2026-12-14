import Connection

namespace LiveUpgrade

open Connection

abbrev Receipt := Event × Bool × List Action

structure Run (α : Type) where
  snapshot : α
  version : Nat
  completed : List Receipt
  pending : List Event
  timers : List (String × Nat)

structure Envelope where
  schema : Nat
  control : State
  closed : Bool

def wrap (s : State) : Envelope := ⟨2, s, decide (s = .Closed)⟩

def upgrade (r : Run State) : Run Envelope :=
  ⟨wrap r.snapshot, r.version, r.completed, r.pending, r.timers⟩

def valid (r : Run Envelope) : Prop :=
  r.version = r.completed.length ∧ r.snapshot.schema = 2 ∧
    (r.snapshot.closed = true ↔ r.snapshot.control = .Closed)

def oldStep (r : Run State) (e : Event) : Run State :=
  let d := step r.snapshot e
  {r with
    snapshot := d.1, version := r.version + 1,
    completed := r.completed ++ [(e, enabled r.snapshot e, d.2)]}

def newStep (r : Run Envelope) (e : Event) : Run Envelope :=
  let s := r.snapshot.control
  let d := stepResult s e
  {r with
    snapshot := wrap d.state, version := r.version + 1,
    completed := r.completed ++ [(e, enabled s e, d.actions.toList)]}

namespace Contract

/-- The new envelope records terminality correctly and preserves the control
state, command version, completed receipts, pending FIFO and live deadlines. -/
def preservation : Prop := ∀ (r : Run State), r.version = r.completed.length →
  let u := upgrade r
  valid u ∧ u.snapshot.control = r.snapshot ∧ u.version = r.version ∧
    u.completed = r.completed ∧ u.pending = r.pending ∧ u.timers = r.timers

/-- Every future sequence of dispatches yields the same state and ordered
receipt outcomes, and the old completed work remains a prefix. -/
def future : Prop := ∀ (r : Run State) (events : List Event),
  let after := events.foldl newStep (upgrade r)
  after = upgrade (events.foldl oldStep r) ∧
  ∃ suffix, after.completed = r.completed ++ suffix

/-- A previously closed connection stays closed after any future sequence. -/
def closed : Prop := ∀ (r : Run State) (events : List Event), r.snapshot = .Closed →
  (events.foldl newStep (upgrade r)).snapshot.closed = true

end Contract

end LiveUpgrade

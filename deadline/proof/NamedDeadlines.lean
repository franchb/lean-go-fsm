import OneShotContract

/- Logical timer rows for one workflow. An arm receives the fresh identifier
   allocated by the store. Other workflows may allocate identifiers in between. -/
namespace NamedDeadlines

structure Key where
  owner : Nat -- a distinct activation on every entry
  name : String
  deriving DecidableEq

structure Row where
  key : Key
  generation : UInt64
  due : UInt64
  deriving DecidableEq

structure Timers where
  high : UInt64
  rows : List Row

def without (s : Timers) (key : Key) : Timers :=
  { s with rows := s.rows.filter (fun r => r.key != key) }

def arm (s : Timers) (r : Row) : Timers :=
  if s.high < r.generation then ⟨r.generation, r :: (without s r.key).rows⟩ else s

def leave (s : Timers) (owner : Nat) : Timers :=
  { s with rows := s.rows.filter (fun r => r.key.owner != owner) }

def precedes (a b : Row) : Prop :=
  a.due < b.due ∨ (a.due = b.due ∧ a.generation ≤ b.generation)

instance (a b : Row) : Decidable (precedes a b) := inferInstanceAs (Decidable (_ ∨ _))

def first : List Row → Option Row
  | [] => none
  | r :: rest => match first rest with
    | none => some r
    | some other => if precedes r other then some r else some other

inductive Command where
  | schedule (row : Row)
  | cancel (key : Key)
  | exitOwner (owner : Nat)
  | deliver (key : Key) (generation now : UInt64)

-- The timeout carries the key and generation that the workflow can dispatch.
def consume (s : Timers) (key : Key) (generation now : UInt64) : Timers × List Row :=
  match first s.rows with
  | none => (s, [])
  | some r =>
    let observed := OneShotContract.observe .Armed ⟨r.generation, r.due⟩ (.Deliver generation now)
    if r.key = key ∧ observed.2 = [.Timeout] then (without s key, [r]) else (s, [])

def step (s : Timers) : Command → Timers × List Row
  | .schedule r => (arm s r, [])
  | .cancel k => (without s k, [])
  | .exitOwner owner => (leave s owner, [])
  | .deliver k g now => consume s k g now

def run (s : Timers) : List Command → Timers × List Row
  | [] => (s, [])
  | c :: cs =>
    let (next, effects) := step s c
    let (last, rest) := run next cs
    (last, effects ++ rest)

-- Persist absolute ticks and identities as columns, plus the generation high-water mark.
structure Saved where
  high : UInt64
  rows : List (Nat × String × UInt64 × UInt64)

def save (s : Timers) : Saved :=
  ⟨s.high, s.rows.map fun r => (r.key.owner, r.key.name, r.generation, r.due)⟩

def restore (saved : Saved) : Timers :=
  ⟨saved.high, saved.rows.map fun (owner, name, gen, due) => ⟨⟨owner, name⟩, gen, due⟩⟩

end NamedDeadlines

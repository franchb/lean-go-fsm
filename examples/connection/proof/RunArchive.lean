import Connection

namespace RunArchive

structure Run where
  snapshot : String
  version : Nat
  terminal : Bool
  pending : List String
  effects : List String
  timers : List String
  receipts : List (String × String)
  archived : Bool

inductive Operation where
  | admit (input : String)
  | replace (snapshot : String)
  | archive

def archive (r : Run) : Run :=
  if r.terminal && r.pending.isEmpty && r.effects.isEmpty && r.timers.isEmpty then
    {r with archived := true}
  else r

def execute (r : Run) : Operation → Run
  | .admit input => if r.archived then r else {r with pending := r.pending ++ [input]}
  | .replace raw => if r.archived then r else {r with snapshot := raw}
  | .archive => archive r

namespace Contract

/-- A new seal requires terminal state and no unresolved work of any kind. -/
def eligible : Prop := ∀ (r : Run), r.archived = false →
  ((archive r).archived = true ↔
    r.terminal = true ∧ r.pending = [] ∧ r.effects = [] ∧ r.timers = [])

/-- All future submissions, upgrades and archive requests leave a sealed run unchanged. -/
def stable : Prop := ∀ (r : Run) (ops : List Operation), r.archived = true →
  ops.foldl execute r = r

/-- Archiving preserves all earlier command replies, regardless of eligibility. -/
def retry : Prop := ∀ (r : Run) id,
  (archive r).receipts.lookup id = r.receipts.lookup id

end Contract

end RunArchive

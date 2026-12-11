import NamedDeadlines

namespace NamedDeadlineContract
open NamedDeadlines

/-- Scheduling or cancelling a timer preserves every row for a different key. -/
def siblings : Prop := ∀ s new other, other.key ≠ new.key →
  (other ∈ (arm s new).rows ↔ other ∈ s.rows) ∧
  (other ∈ (without s new.key).rows ↔ other ∈ s.rows)

/-- A fresh arm replaces the key's entire previous row with the new absolute tick
    and generation. Cancelling the key clears every old row for it. -/
def replaceKey : Prop := ∀ s new, s.high < new.generation →
  ((arm s new).rows.filter (fun r => r.key == new.key)) = [new] ∧
  ((without s new.key).rows.filter (fun r => r.key == new.key)) = []

/-- Leaving an activation removes all and only that activation's timer rows. -/
def exitScope : Prop := ∀ s o row, row ∈ (leave s o).rows ↔ row ∈ s.rows ∧ row.key.owner ≠ o

/-- The selected timer is earliest, with equal instants ordered by arm generation. -/
def earliest : Prop := ∀ rows, (first rows = none ↔ rows = []) ∧
  ∀ selected, first rows = some selected → selected ∈ rows ∧
    ∀ r ∈ rows, selected.due ≤ r.due ∧ (selected.due = r.due → selected.generation ≤ r.generation)

/-- A callback produces exactly the first owned timer's intent once its absolute tick is due.
    Obsolete generations, foreign keys, out-of-order callbacks and early observations are silent. -/
def delivery : Prop := ∀ s key gen now,
  match first s.rows with
  | some r => if r.key = key ∧ r.generation = gen ∧ r.due ≤ now then
      consume s key gen now = (without s key, [r])
    else consume s key gen now = (s, [])
  | none => consume s key gen now = (s, [])

/-- After a successful expiry, its callback remains silent across any future commands. -/
def retired : Prop := ∀ s key gen now, (∀ r ∈ s.rows, r.generation ≤ s.high) →
  (consume s key gen now).2 ≠ [] → ∀ commands later,
  let last := (run (consume s key gen now).1 commands).1
  consume last key gen later = (last, [])

/-- At any trace cut, restoring the saved rows preserves original due instants and
    the entire subsequent state and ordered intent trace under the same observations. -/
def restart : Prop := ∀ s before after,
  let cut := (run s before).1
  (restore (save cut)).rows.map Row.due = cut.rows.map Row.due ∧
  run (restore (save cut)) after = run cut after

end NamedDeadlineContract

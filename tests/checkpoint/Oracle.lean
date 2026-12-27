import CheckpointModel

open CheckpointModel

private def a : Occurrence := ⟨10, 1⟩
private def b : Occurrence := ⟨20, 2⟩
private def c : Occurrence := ⟨30, 3⟩

private def reply (s : State) (row : Occurrence) (attempt : UInt64)
    (result : Option Receipt) : State :=
  match result with
  | none => s
  | some r => step s (.receipt ⟨7, row, attempt⟩ r)

private def observe (s : State) : String :=
  if s.unknown.isSome then "unknown"
  else s!"{s.saved}/{propose s false}/{propose s true}"

/-- Four receipt states per occurrence, two policies, four storage outcomes.
Compare before the save, after the reply, after readback and after a late B. -/
def main : IO Unit := do
  let submitted := run (initial 7 5) [.batch [a,b,c], .submit a 1, .submit b 2, .submit c 3]
  let replies : List (String × Option Receipt) :=
    [("-", none), ("C", some .confirmed), ("T", some .timeout), ("F", some .failed)]
  for (ka, ra) in replies do
    for (kb, rb) in replies do
      for (kc, rc) in replies do
        let s := reply (reply (reply submitted c 3 rc) a 1 ra) b 2 rb
        for whole in [false, true] do
          let policy := if whole then "whole" else "prefix"
          for (outcome, result) in [("ok", Save.saved), ("failed", .failed),
              ("lost-old", .unknown), ("lost-new", .unknown)] do
            let written := step s (.save whole result)
            let offered := propose s whole
            let write := if s.saved < offered then toString offered else "-"
            let stored := if outcome = "lost-new" || outcome = "ok" then offered else s.saved
            let settled := if written.unknown.isSome then step written (.readback stored) else written
            let late := reply settled b 2 (some .confirmed)
            IO.println (String.intercalate " " [ka ++ kb ++ kc, policy, outcome,
              observe s, observe written, observe settled, observe late, write, toString stored])

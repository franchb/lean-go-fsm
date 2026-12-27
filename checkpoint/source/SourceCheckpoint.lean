namespace SourceCheckpoint

/-- Fold an ordered batch from the saved position with blocked = false. -/
structure Frontier where
  through : UInt64
  blocked : Bool

def scan (frontier : Frontier) (position : UInt64) (confirmed : Bool) : Frontier :=
  if frontier.blocked then frontier
  else if confirmed then ⟨position, false⟩
  else ⟨frontier.through, true⟩

/-- A whole batch requires every receipt, even those after the first gap. -/
def choose (saved : UInt64) (frontier : Frontier) (whole : Bool) : UInt64 :=
  if whole then (if frontier.blocked then saved else frontier.through) else frontier.through

end SourceCheckpoint

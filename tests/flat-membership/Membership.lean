import GoParcel

open LeanGoFsm GoParcel

def main : IO Unit := do
  for state in Fintype.elems (α := State) do
    for node in Fintype.elems (α := Node) do
      IO.println s!"{reprStr state}\t{reprStr node}\t{inState state node}"

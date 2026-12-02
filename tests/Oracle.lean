import Order
import Connection

open LeanGoFsm

/-- Run the original Lean transition for every state/event pair, including unreachable states. -/
private def rows [Fintype S] [Fintype E] [Repr S] [Repr E] [Repr A]
    (step : S → E → S × List A) : IO Unit := do
  for s in (Fintype.elems (α := S)) do
    for e in (Fintype.elems (α := E)) do
      let (t, as) := step s e
      IO.println (String.intercalate "\t" ([reprStr s, reprStr e, reprStr t] ++ as.map reprStr))

def main : List String → IO UInt32
  | ["order"] => rows Order.step *> pure 0
  | ["connection"] => rows Connection.step *> pure 0
  | _ => do IO.eprintln "expected order or connection"; return 2

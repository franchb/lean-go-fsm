import Order
import Connection
import Rollout

open LeanGoFsm

/-- Run the original Lean transition for every state/event pair, including unreachable states. -/
private def rows [Fintype S] [Fintype E] [Repr S] [Repr E] [Repr A]
    (step : S → E → S × List A) : IO Unit := do
  for s in (Fintype.elems (α := S)) do
    for e in (Fintype.elems (α := E)) do
      let (t, as) := step s e
      IO.println (String.intercalate "\t" ([reprStr s, reprStr e, reprStr t] ++ as.map reprStr))

/-- Evaluate the two-component interpreter independently of the specialized table. -/
private def rolloutRows : IO Unit := do
  for s in (Fintype.elems (α := RolloutModel.Pair)) do
    for e in (Fintype.elems (α := RolloutModel.Signal)) do
      let (t, actions) := RolloutModel.model.step s e
      let stateID p := "Rollout.State." ++ RolloutModel.configuration p
      let eventID := "Rollout.Event." ++ RolloutModel.signal e
      let outputs := actions.map fun a => "Rollout.Action." ++ RolloutModel.effect a
      IO.println (String.intercalate "\t" ([stateID s, eventID, stateID t] ++ outputs))

def main : List String → IO UInt32
  | ["order"] => rows Order.step *> pure 0
  | ["connection"] => rows Connection.step *> pure 0
  | ["rollout"] => rolloutRows *> pure 0
  | _ => do IO.eprintln "expected order, connection or rollout"; return 2

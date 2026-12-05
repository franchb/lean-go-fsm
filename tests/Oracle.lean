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

open RolloutModel RolloutRegions in
/-- Keep the independent product as the oracle for original observations. For reviews and
the terminal state, evaluate the region interpreter with reversed discovery order. -/
private def rolloutRows : IO Unit := do
  for s in configs do
    for o in (Fintype.elems (α := Observation)) do
      let (t, actions) := match s, o with
        | some p, .sample e =>
          let (next, out) := model.step p e
          (some next, out.map Sum.inl)
        | _, _ => dispatch [.target, .containers] s o
      let stateID p := "Rollout.State." ++ stateName p
      let eventID := "Rollout.Event." ++ observationName o
      let outputs := actions.map fun a => "Rollout.Action." ++ outputName a
      IO.println (String.intercalate "\t" ([stateID s, eventID, stateID t] ++ outputs))

open ConnectionChart in
/-- Exercise the hierarchical connection interpreter before table specialization. -/
private def connectionRows : IO Unit := do
  for s in (Fintype.elems (α := Leaf)) do
    for e in (Fintype.elems (α := Signal)) do
      let (next, actions) := chart.step (s, ()) e
      IO.println (String.intercalate "\t" (["Connection.State." ++ shortName s,
        "Connection.Event." ++ shortName e, "Connection.State." ++ shortName next.1] ++
        actions.map (fun a => "Connection.Action." ++ shortName a)))

def main : List String → IO UInt32
  | ["order"] => rows Order.step *> pure 0
  | ["connection"] => connectionRows *> pure 0
  | ["rollout"] => rolloutRows *> pure 0
  | _ => do IO.eprintln "expected order, connection or rollout"; return 2

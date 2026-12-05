import UploadChart

open LeanGoFsm UploadChart

private def shallow : Statechart Leaf Node Signal Effect 1 := {chart with historyDepth := fun _ => .shallow}

example : let paused := (shallow.step (.AwaitingAck, History.empty 1) .Pause).1
    shallow.step paused .Resume = ((.Sending, some .Part, ()), [.SendPart]) := rfl

/-- Compare the same nested chart and events, changing only the Transfer slot's depth. -/
def main : IO Unit := do
  let shallowTable := shallow.table wellFormed stateName shortName shortName
  let size (t : FlatTable) := (t.states.length, t.rows.length)
  let counts := (size shallowTable, size table)
  IO.println s!"(reachable configurations, handled rows): shallow {counts.1}, deep {counts.2}"
  unless counts == ((9, 18), (13, 27)) do
    throw (IO.userError "upload history table sizes changed")

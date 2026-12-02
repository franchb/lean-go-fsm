import LeanGoFsm

fsm Light where
  states [Off, On] events [Press] actions [Click, Ring] initial Off
  transitions { Off on Press => On emits [Click, Ring, Click] }
  default stay

example : Light.step .Off .Press = (.On, [.Click, .Ring, .Click]) := by decide +kernel
example : Light.machine.transition_forbidden .On .Press := by decide +kernel
example : Light.machine.precedes .Click .Ring := by decide +kernel
example : ¬ Light.machine.precedes .Ring .Click := by decide +kernel
example : Light.machine.bounded_reach (· == .On) 1 := by decide +kernel
example : ¬ Light.machine.bounded_reach (· == .On) 0 := by decide +kernel

/-- error: missing transition for On on Press -/
#guard_msgs in
fsm Missing where
  states [Off, On] events [Press] actions [Click] initial Off
  transitions { Off on Press => On emits [] }

/-- error: duplicate transition for Off on Press -/
#guard_msgs in
fsm Duplicate where
  states [Off] events [Press] actions [Click] initial Off
  transitions { Off on Press => Off emits [], Off on Press => Off emits [Click] }

fsm Toggle where
  states [Off, On] events [Press] actions [Click] initial On
  transitions { Off on Press => Off emits [] } default stay

example : Toggle.initialState = Toggle.State.On := rfl
example : Toggle.machine.init = Toggle.initialState := rfl
example : Toggle.enabled .Off .Press = true := rfl
example : Toggle.enabled .On .Press = false := rfl

def doorTable : LeanGoFsm.FlatTable := ⟨["Closed", "Open"], ["Push"], ["Click"],
  "Closed", ["Click"], [⟨"Closed", "Push", "Open", ["Click"]⟩]⟩

specialize_fsm Door from doorTable
example : Door.startResult.actions.toList = [.Click] := rfl
example : Door.step .Closed .Push = (.Open, [.Click]) := rfl
example : Door.enabled .Open .Push = false := rfl

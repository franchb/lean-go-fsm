import LeanGoFsm.DSL

fsm OneShot where
  states [Inactive, Armed, Spent]
  events [Arm, Cancel, Expire, Ignore]
  actions [Timeout]
  initial Inactive
  transitions {
    Inactive on Arm => Armed emits [],
    Armed on Cancel => Inactive emits [],
    Spent on Cancel => Inactive emits [],
    Armed on Expire => Spent emits [Timeout]
  } default stay

namespace OneShot

structure Data where
  activation : UInt64
  due : UInt64
  deriving DecidableEq, Repr

inductive Input where
  | Enter (due : UInt64)
  | Exit
  | Deliver (token now : UInt64)
  deriving DecidableEq, Repr

def classify (d : Data) : Input → Event
  | .Enter _ => if d.activation < 0xffffffffffffffff then .Arm else .Ignore
  | .Exit => .Cancel
  | .Deliver token now => if token = d.activation then (if d.due ≤ now then .Expire else .Ignore) else .Ignore

structure InputResult where
  state : State
  data : Data
  actions : Actions

set_option backward.match.sparseCases false in
def stepInput (s : State) (d : Data) (i : Input) : InputResult :=
  let e := classify d i
  let r := stepResult s e
  let after := if enabled s e then
    match i with
    | .Enter due => ⟨d.activation + 1, due⟩
    | _ => ⟨d.activation, 0⟩
    else d
  ⟨r.state, after, r.actions⟩

end OneShot

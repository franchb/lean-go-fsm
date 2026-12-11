import LeanGoFsm.DSL

fsm ApprovalHold where
  states [Idle, Pending]
  events [Begin, Limit, Approve, Cancel, Ignore]
  actions [Requested, Exhausted, Busy, Released, Withdrawn]
  initial Idle
  transitions {
    Idle on Begin => Pending emits [Requested],
    Idle on Limit => Idle emits [Exhausted],
    Pending on Begin => Pending emits [Busy],
    Pending on Limit => Pending emits [Busy],
    Pending on Approve => Idle emits [Released],
    Pending on Cancel => Idle emits [Withdrawn]
  } default stay

namespace ApprovalHold

structure Data where
  owner : UInt64
  attempt : UInt64
  deriving DecidableEq, Repr

inductive Input where
  | Prepare
  | Approve (owner attempt : UInt64)
  | Cancel (owner attempt : UInt64)
  deriving DecidableEq, Repr

def decision (d : Data) (owner attempt : UInt64) (e : Event) : Event :=
  if owner = d.owner then (if attempt = d.attempt then e else .Ignore) else .Ignore

def classify (d : Data) : Input → Event
  | .Prepare => if d.attempt < 0xffffffffffffffff then .Begin else .Limit
  | .Approve owner attempt => decision d owner attempt .Approve
  | .Cancel owner attempt => decision d owner attempt .Cancel

set_option backward.match.sparseCases false in
def update (d : Data) : State → Event → Data
  | .Idle, .Begin => {d with attempt := d.attempt + 1}
  | _, _ => d

structure InputResult where
  state : State
  data : Data
  actions : Actions

def stepInput (s : State) (d : Data) (i : Input) : InputResult :=
  let e := classify d i
  let r := stepResult s e
  ⟨r.state, update d s e, r.actions⟩

end ApprovalHold

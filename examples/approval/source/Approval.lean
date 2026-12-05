import LeanGoFsm.DSL
import LeanGoFsm.GuardedChoice

fsm Approval where
  states [Pending, InReview, Approved]
  events [Review, Approve, Ignore]
  actions [QueueReview, ReleaseFunds]
  initial Pending
  transitions {
    Pending on Review => InReview emits [QueueReview],
    Pending on Approve => Approved emits [ReleaseFunds]
  } default stay

namespace Approval

def scores : List UInt8 := (List.range 256).map UInt8.ofNat

guarded_choice decision (score : UInt8) : Event where
  exclusive over scores
  | review if score < 70 => .Review
  | approve if 70 ≤ score => .Approve

structure Data where
  branch : Event
  deriving DecidableEq, Repr

structure Input where
  score : UInt8
  deriving DecidableEq, Repr

structure InputResult where
  state : State
  data : Data
  actions : Actions

def stepInput (s : State) (d : Data) (i : Input) : InputResult :=
  let event := decision i.score .Ignore
  let r := stepResult s event
  ⟨r.state, if enabled s event then ⟨event⟩ else d, r.actions⟩

end Approval

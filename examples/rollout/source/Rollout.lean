import LeanGoFsm.ProductTable

namespace RolloutModel
open LeanGoFsm

/- Each component tracks its latest accepted observation for one pod.
Initially it has no positive observation. Duplicate observations emit nothing. -/
fsm Condition where
  states [Down, Up]
  events [Positive, Negative]
  actions [Changed]
  initial Down
  transitions {
    Down on Positive => Up emits [Changed],
    Up on Negative => Down emits [Changed]
  } default stay

def handlers : Machine.Handlers Condition.machine :=
  ⟨Condition.enabled, by intro s e h; cases s <;> cases e <;> first | rfl | contradiction⟩
abbrev Pair := Condition.State × Condition.State
abbrev Signal := Condition.Event ⊕ Condition.Event
abbrev Effect := Condition.Action ⊕ Condition.Action

def configuration : Pair → String
  | (.Down, .Down) => "NeitherReady" | (.Up, .Down) => "ContainersOnly"
  | (.Down, .Up) => "TargetOnly" | (.Up, .Up) => "BothReady"
def signal : Signal → String
  | .inl .Positive => "ContainersReady" | .inl .Negative => "ContainersNotReady"
  | .inr .Positive => "TargetHealthy" | .inr .Negative => "TargetUnhealthy"
def effect : Effect → String
  | .inl .Changed => "ContainersChanged" | .inr .Changed => "TargetChanged"

def model := Condition.machine.product Condition.machine
def table := Condition.machine.productTable Condition.machine handlers handlers configuration signal effect
end RolloutModel

specialize_fsm Rollout from RolloutModel.table

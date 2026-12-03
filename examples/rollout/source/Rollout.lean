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
abbrev ComponentEffect := Condition.Action ⊕ Condition.Action
abbrev Effect := ComponentEffect ⊕ PredicateChange

def configuration : Pair → String
  | (.Down, .Down) => "NeitherReady" | (.Up, .Down) => "ContainersOnly"
  | (.Down, .Up) => "TargetOnly" | (.Up, .Up) => "BothReady"
def signal : Signal → String
  | .inl .Positive => "ContainersReady" | .inl .Negative => "ContainersNotReady"
  | .inr .Positive => "TargetHealthy" | .inr .Negative => "TargetUnhealthy"
def effect : Effect → String
  | .inl (.inl .Changed) => "ContainersChanged" | .inl (.inr .Changed) => "TargetChanged"
  | .inr .becameTrue => "BecameReady" | .inr .becameFalse => "LostReady"

def ready (s : Pair) := s.1 == .Up && s.2 == .Up
def base := Condition.machine.product Condition.machine
def model := base.onChange ready
def table := model.toFlatTable
  ((Condition.machine.productHandlers Condition.machine handlers handlers).onChange ready)
  configuration signal effect
end RolloutModel

specialize_fsm Rollout from RolloutModel.table

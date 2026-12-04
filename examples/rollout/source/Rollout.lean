import LeanGoFsm.ProductTable

namespace RolloutModel
open LeanGoFsm

/- Each component tracks its latest accepted observation for one pod.
Initially it has no positive observation. Duplicate observations emit nothing. -/
fsm Condition where
  states [Down, Up]
  events [Positive, Negative, Unobserved]
  actions [Changed]
  initial Down
  transitions {
    Down on Positive => Up emits [Changed],
    Up on Negative => Down emits [Changed]
  } default stay

def handlers : Machine.Handlers Condition.machine :=
  ⟨Condition.enabled, by intro s e h; cases s <;> cases e <;> first | rfl | contradiction⟩
abbrev Pair := Condition.State × Condition.State
inductive Signal where
  | containers (up : Bool)
  | target (up : Bool)
  | observed (containersUp targetUp : Bool)
  deriving DecidableEq

instance : Fintype Signal where
  elems := [.containers true, .containers false, .target true, .target false,
    .observed false false, .observed true false, .observed false true, .observed true true]
  complete s := by
    cases s with
    | containers b | target b => cases b <;> decide
    | observed a b => cases a <;> cases b <;> decide

def reading (up : Bool) : Condition.Event := if up then .Positive else .Negative

def toContainers : Signal → Condition.Event
  | .containers b | .observed b _ => reading b
  | .target _ => .Unobserved

def toTarget : Signal → Condition.Event
  | .target b | .observed _ b => reading b
  | .containers _ => .Unobserved

abbrev ComponentEffect := Condition.Action ⊕ Condition.Action
abbrev Effect := ComponentEffect ⊕ PredicateChange

def configuration : Pair → String
  | (.Down, .Down) => "NeitherReady" | (.Up, .Down) => "ContainersOnly"
  | (.Down, .Up) => "TargetOnly" | (.Up, .Up) => "BothReady"
def signal : Signal → String
  | .containers true => "ContainersReady" | .containers false => "ContainersNotReady"
  | .target true => "TargetHealthy" | .target false => "TargetUnhealthy"
  | .observed false false => "ObserveNeitherReady" | .observed true false => "ObserveContainersOnly"
  | .observed false true => "ObserveTargetOnly" | .observed true true => "ObserveBothReady"
def effect : Effect → String
  | .inl (.inl .Changed) => "ContainersChanged" | .inl (.inr .Changed) => "TargetChanged"
  | .inr .becameTrue => "BecameReady" | .inr .becameFalse => "LostReady"

def ready (s : Pair) := s.1 == .Up && s.2 == .Up
def base := Condition.machine.syncProduct Condition.machine toContainers toTarget
def model := base.onChange ready
def table := model.toFlatTable
  ((Condition.machine.syncProductHandlers Condition.machine toContainers toTarget handlers handlers).onChange ready)
  configuration signal effect
end RolloutModel

specialize_fsm Rollout from RolloutModel.table

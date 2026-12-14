import Connection

namespace WorkflowHistory

/-- Serialized fields model opaque Go snapshots, replies, effect and timer intents. -/
structure Decision where
  snapshot : String
  accepted : Bool
  reason : String
  reply : String
  effects : List String
  timers : List String
  deriving DecidableEq

abbrev Step := String → String → Decision
abbrev History := List (String × Decision)

def record (step : Step) (s : String) : List String → History
  | [] => []
  | input :: rest =>
    let d := step s input
    (input, d) :: record step d.snapshot rest

def replay (step : Step) (s : String) : History → Option String
  | [] => some s
  | (input, expected) :: rest =>
    let d := step s input
    if d = expected then replay step d.snapshot rest else none

def dispatch (step : Step) (s : String) (inputs : List String) :=
  inputs.foldl (fun state input => (step state input).snapshot) s

namespace Contract

/-- Replaying all committed decisions including refusals reconstructs live dispatch. -/
def reconstruction : Prop := ∀ step s inputs,
  replay step s (record step s inputs) = some (dispatch step s inputs)

/-- Successful replay of any supplied history agrees with executing its inputs. -/
def checkedResult : Prop := ∀ step s history final, replay step s history = some final →
  dispatch step s (history.map Prod.fst) = final

/-- Any different decision at the next entry fails replay, regardless of the suffix. -/
def divergence : Prop := ∀ (step : Step) s input expected rest, step s input ≠ expected →
  replay step s ((input, expected) :: rest) = none

end Contract

end WorkflowHistory

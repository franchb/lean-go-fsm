import LeanGoFsm.ProductTable
import LeanGoFsm.Regions

open LeanGoFsm

namespace ProductTests
fsm Local where
  states [Off, On]
  events [Set, Hold]
  actions [First, Last]
  initial Off
  transitions {
    Off on Set => On emits [First, Last, First],
    On on Set => Off emits [Last],
    On on Hold => On emits []
  } default stay

private def handlers : Machine.Handlers Local.machine :=
  ⟨Local.enabled, by intro s e h; cases s <;> cases e <;> first | rfl | contradiction⟩

private def stateName : Local.State × Local.State → String
  | (.Off,.Off) => "Neither" | (.On,.Off) => "LeftOnly"
  | (.Off,.On) => "RightOnly" | (.On,.On) => "Both"
private def eventName : Local.Event ⊕ Local.Event → String
  | .inl .Set => "LeftSet" | .inr .Set => "RightSet"
  | .inl .Hold => "LeftHold" | .inr .Hold => "RightHold"
private def actionName : Local.Action ⊕ Local.Action → String
  | .inl .First => "LeftFirst" | .inr .First => "RightFirst"
  | .inl .Last => "LeftLast" | .inr .Last => "RightLast"

specialize_fsm Pair from Local.machine.productTable Local.machine handlers handlers stateName eventName actionName

example : Pair.initialState = .Neither := rfl
example : Pair.enabled .LeftOnly .LeftHold = true := rfl
example : Pair.enabled .LeftOnly .RightHold = false := rfl
example : Pair.machine.run [.RightSet, .LeftSet, .LeftHold] =
    (.Both, [.RightFirst, .RightLast, .RightFirst, .LeftFirst, .LeftLast, .LeftFirst]) := rfl
private def observedAction : Local.Action ⊕ PredicateChange → String
  | .inl .First => "First" | .inl .Last => "Last"
  | .inr .becameTrue => "Activated" | .inr .becameFalse => "Deactivated"

private def isOn (s : Local.State) := s == .On

specialize_fsm Observed from (Local.machine.onChange isOn).toFlatTable
  (handlers.onChange isOn) (fun s => if isOn s then "On" else "Off")
  (fun e => if e == .Set then "Set" else "Hold") observedAction

example : Observed.enabled .On .Hold = true := rfl
example : Observed.enabled .Off .Hold = false := rfl
example : Observed.machine.run [.Hold, .Set, .Hold, .Set] =
    (.Off, [.First, .Last, .First, .Activated, .Last, .Deactivated]) := rfl

private def sync := Local.machine.syncProduct Local.machine Prod.fst Prod.snd
private def syncHandlers := Local.machine.syncProductHandlers Local.machine Prod.fst Prod.snd handlers handlers

example : sync.step (.Off, .On) (.Set, .Set) =
    ((.On, .Off), [.inl .First, .inl .Last, .inl .First, .inr .Last]) := rfl
example : syncHandlers.enabled (.Off, .Off) (.Hold, .Hold) = false := rfl
example : syncHandlers.enabled (.On, .Off) (.Hold, .Hold) = true := rfl
example : syncHandlers.enabled (.Off, .On) (.Hold, .Hold) = true := rfl
/-- The rejected parent exit cannot block a compatible transition from the other region. -/
private inductive Move where | left | right | parent deriving DecidableEq

private def exitSets : Move → List Bool
  | .left => [false] | .right => [true] | .parent => [false, true]

example : Regions.resolve exitSets [.left, .parent, .right] [.right, .parent, .left] =
    [.left, .right] := rfl
example : Regions.resolve exitSets [.parent, .left, .right] [.right, .parent, .left] =
    [.parent] := rfl
end ProductTests

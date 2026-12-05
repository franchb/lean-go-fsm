import CheckoutChart

namespace CompletionTests
open LeanGoFsm CheckoutChart

-- A final leaf has an eventless fallback, while its parent handles completion.
private def competing : CompletionChart Leaf Node Input Effect 0 :=
  {workflow with chart := {chart with handle := fun n t => match n, t with
    | .ValidationDone, .always => some (.external (.direct .CheckingPayment) [])
    | _, _ => chart.handle n t}}

example : competing.micro ⟨(.ValidationDone, ()), true⟩ =
    some (⟨(.Approved, ()), false⟩, [.CloseValidation, .ApproveOrder]) := by rfl

example : competing.micro ⟨(.ValidationDone, ()), false⟩ =
    some (⟨(.CheckingPayment, ()), false⟩, [.CheckPayment]) := by rfl

-- Only the parent receives completion. Its missing handler leaves the eventless fallback eligible.
private def unhandled : CompletionChart Leaf Node Input Effect 0 :=
  {competing with chart := {competing.chart with handle := fun n t => match n, t with
    | .Validating, .done => none
    | .ValidationDone, .done => some (.stay [.ApproveOrder])
    | _, _ => competing.chart.handle n t}}

example : unhandled.micro ⟨(.ValidationDone, ()), true⟩ =
    some (⟨(.ValidationDone, ()), false⟩, []) := by rfl

example : unhandled.micro ⟨(.ValidationDone, ()), false⟩ =
    some (⟨(.CheckingPayment, ()), false⟩, [.CheckPayment]) := by rfl

-- A targetless completion handler consumes the notification without re-entering the final child.
private def staying : CompletionChart Leaf Node Input Effect 0 :=
  {workflow with chart := {chart with handle := fun n t => match n, t with
    | .Validating, .done => some (.stay [.ApproveOrder])
    | _, _ => chart.handle n t}}

example : staying.micro ⟨(.ValidationDone, ()), true⟩ =
    some (⟨(.ValidationDone, ()), false⟩, [.ApproveOrder]) := by rfl

example : staying.micro ⟨(.ValidationDone, ()), false⟩ = none := by rfl

end CompletionTests

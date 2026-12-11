import CheckoutChart

namespace CompletionTests
open LeanGoFsm CheckoutChart

-- A final leaf has an eventless fallback, while its parent handles completion.
private def competing : CompletionChart Leaf Node Signal Op 0 :=
  {workflow with chart := {chart with handle := fun n t => match n, t with
    | .ValidationDone, .always => some (.external (.direct .CheckingPayment) [])
    | _, _ => chart.handle n t}}

example : competing.micro ⟨(.ValidationDone, ()), true⟩ =
    some (⟨(.Approved, ()), false⟩, [.emit .CloseValidation, .emit .ApproveOrder]) := by rfl

example : competing.micro ⟨(.ValidationDone, ()), false⟩ =
    some (⟨(.CheckingPayment, ()), false⟩, [.emit .CheckPayment]) := by rfl

-- Only the parent receives completion. Its missing handler leaves the eventless fallback eligible.
private def unhandled : CompletionChart Leaf Node Signal Op 0 :=
  {competing with chart := {competing.chart with handle := fun n t => match n, t with
    | .Validating, .done => none
    | .ValidationDone, .done => some (.stay [.emit .ApproveOrder])
    | _, _ => competing.chart.handle n t}}

example : unhandled.micro ⟨(.ValidationDone, ()), true⟩ =
    some (⟨(.ValidationDone, ()), false⟩, []) := by rfl

example : unhandled.micro ⟨(.ValidationDone, ()), false⟩ =
    some (⟨(.CheckingPayment, ()), false⟩, [.emit .CheckPayment]) := by rfl

-- A targetless completion handler consumes the notification without re-entering the final child.
private def staying : CompletionChart Leaf Node Signal Op 0 :=
  {workflow with chart := {chart with handle := fun n t => match n, t with
    | .Validating, .done => some (.stay [.emit .ApproveOrder])
    | _, _ => chart.handle n t}}

example : staying.micro ⟨(.ValidationDone, ()), true⟩ =
    some (⟨(.ValidationDone, ()), false⟩, [.emit .ApproveOrder]) := by rfl

example : staying.micro ⟨(.ValidationDone, ()), false⟩ = none := by rfl

-- Repeated events remain distinct. Each A appends its C behind the existing work.
example : (checkout.drain queueRank queue_decreases (.ReadyToCharge, ()) [.A, .B, .A]).val.2 =
    [.AuditA, .AuditB, .AuditA, .AuditC, .AuditC] := by decide +kernel

-- A raised event with no active handler is consumed without emitting effects.
example : let result := (checkout.drain queueRank queue_decreases (.CheckingAddress, ()) [.A, .B]).val
    result.1.1 = .CheckingAddress ∧ result.2 = [] := by decide +kernel

-- The same FIFO collects instructions from entry, parent completion, and automatic rules.
private def lifecycle : CompletionChart Leaf Node Signal Op 0 :=
  {workflow with chart := {chart with
    entry := fun n => if n = .Initializing then [.raise .A] else chart.entry n
    handle := fun n t => match n, t with
      | .Validating, .done => some (.external (.direct .Approved) [.raise .C])
      | .Approved, .always => some (.external (.direct .ReadyToCharge) [.raise .B])
      | _, _ => chart.handle n t}}

private theorem lifecycle_decreases : lifecycle.Decreases rank := by
  rintro ⟨⟨leaf, memory⟩, pending⟩
  cases memory; cases leaf <;> cases pending <;> decide +kernel

example : Instruction.events (lifecycle.start rank lifecycle_decreases).2 = [.A] := by decide +kernel

example : Instruction.events (lifecycle.step rank lifecycle_decreases (.CheckingPayment, ())
    (.inl .VerifyAndAudit)).2 = [.A, .B, .C, .B] := by decide +kernel

-- Deliberately return a wildcard for every trigger. Only a public delivery may select it.
private def withWildcard : CompletionChart Leaf Node Signal Op 0 :=
  {workflow with chart := {chart with wildcard := some fun _ _ => some (.stay [.emit .AuditA])}}

private theorem wildcard_decreases : withWildcard.Decreases rank := by
  rintro ⟨⟨leaf, memory⟩, pending⟩
  cases memory; cases leaf <;> cases pending <;> decide +kernel

private def wildcardQueue : RaisedChart Leaf Node Input Audit Effect 0 :=
  ⟨withWildcard, rank, wildcard_decreases⟩

-- An unhandled public input takes the wildcard, an unhandled raised event is consumed,
-- and an eligible raised rule still runs. None of these stable leaves has an automatic rule.
example : (wildcardQueue.burst (.CheckingAddress, ()) (.inl .Cancel)).2 = [.emit .AuditA] := by decide +kernel
example : (wildcardQueue.burst (.CheckingAddress, ()) (.inr .A)).2 = [] := by decide +kernel
example : (wildcardQueue.burst (.ReadyToCharge, ()) (.inr .B)).2 = [.emit .AuditB] := by decide +kernel

-- A pending notification without a parent handler clears even with a wildcard in scope.
private def noDone : CompletionChart Leaf Node Signal Op 0 :=
  {withWildcard with chart := {withWildcard.chart with handle := fun n t => match t with
    | .done => none
    | _ => chart.handle n t}}

example : noDone.micro ⟨(.ValidationDone, ()), true⟩ = some (⟨(.ValidationDone, ()), false⟩, []) := rfl
example : withWildcard.micro ⟨(.CheckingAddress, ()), false⟩ = none := rfl

end CompletionTests

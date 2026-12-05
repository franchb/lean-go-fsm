import LeanGoFsm.Completion

namespace CheckoutChart
open LeanGoFsm

inductive Leaf where | Initializing | CheckingAddress | CheckingPayment | ValidationDone | Approved | ReadyToCharge
  deriving DecidableEq, Repr
inductive Node where | Initializing | Validating | CheckingAddress | CheckingPayment | ValidationDone | Approved | ReadyToCharge
  deriving DecidableEq, Repr
inductive Input where | AddressVerified | PaymentVerified
  deriving DecidableEq, Repr
inductive Effect where
  | OpenCheckout | BeginValidation | CheckAddress | CheckPayment | RecordPayment
  | MarkValidated | CloseValidation | ApproveOrder | NotifyReady
  deriving DecidableEq, Repr

instance : Fintype Leaf := ⟨[.Initializing, .CheckingAddress, .CheckingPayment, .ValidationDone, .Approved, .ReadyToCharge],
  by intro l; cases l <;> decide⟩
instance : Fintype Node := ⟨[.Initializing, .Validating, .CheckingAddress, .CheckingPayment, .ValidationDone, .Approved, .ReadyToCharge],
  by intro n; cases n <;> decide⟩
instance : Fintype Input := ⟨[.AddressVerified, .PaymentVerified], by intro e; cases e <;> decide⟩
instance : Fintype Effect := ⟨[.OpenCheckout, .BeginValidation, .CheckAddress, .CheckPayment, .RecordPayment,
  .MarkValidated, .CloseValidation, .ApproveOrder, .NotifyReady], by intro a; cases a <;> decide⟩

def chart : Statechart Leaf Node (Trigger Input) Effect 0 where
  initial := .Initializing
  path
    | .Initializing => [.Initializing]
    | .CheckingAddress => [.Validating, .CheckingAddress]
    | .CheckingPayment => [.Validating, .CheckingPayment]
    | .ValidationDone => [.Validating, .ValidationDone]
    | .Approved => [.Approved]
    | .ReadyToCharge => [.ReadyToCharge]
  initialLeaf
    | .Initializing => .Initializing
    | .Validating | .CheckingAddress => .CheckingAddress
    | .CheckingPayment => .CheckingPayment
    | .ValidationDone => .ValidationDone
    | .Approved => .Approved
    | .ReadyToCharge => .ReadyToCharge
  slot _ := none
  entry
    | .Initializing => [.OpenCheckout]
    | .Validating => [.BeginValidation]
    | .CheckingAddress => [.CheckAddress]
    | .CheckingPayment => [.CheckPayment]
    | .ValidationDone => [.MarkValidated]
    | .ReadyToCharge => [.NotifyReady]
    | .Approved => []
  exitActions | .Validating => [.CloseValidation] | _ => []
  handle
    | .Initializing, .always => some (.external (.direct .Validating) [])
    | .CheckingAddress, .input .AddressVerified => some (.external (.direct .CheckingPayment) [])
    | .CheckingPayment, .input .PaymentVerified => some (.external (.direct .ValidationDone) [.RecordPayment])
    | .Validating, .done => some (.external (.direct .Approved) [.ApproveOrder])
    | .Approved, .always => some (.external (.direct .ReadyToCharge) [])
    | _, _ => none

theorem wellFormed : chart.WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> decide
  · intro n; cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro n m; cases n <;> cases m <;> decide
  · intro _ _ i; exact Fin.elim0 i

def workflow : CompletionChart Leaf Node Input Effect 0 := ⟨chart, (· == .ValidationDone)⟩

def rank (i : CompletionChart.Internal Leaf Node 0) : Nat :=
  (match i.config.1 with | .Initializing | .Approved => 1 | .ValidationDone => 2 | _ => 0) +
    (if i.pending then 1 else 0)

theorem decreasing : workflow.Decreases rank := by
  rintro ⟨⟨leaf, memory⟩, pending⟩
  cases memory; cases leaf <;> cases pending <;> decide +kernel

private def shortName [Repr T] (x : T) := ((reprStr x).splitOn ".").getLast!

def table := workflow.table wellFormed rank decreasing (fun s => shortName s.1) shortName shortName

end CheckoutChart

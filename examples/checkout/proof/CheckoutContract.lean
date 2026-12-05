import Checkout

namespace CheckoutContract
open LeanGoFsm Checkout CheckoutChart

def config (s : State) : Statechart.Config Leaf CheckoutChart.Node 0 :=
  (match s with
    | .CheckingAddress => .CheckingAddress
    | .CheckingPayment => .CheckingPayment
    | .ReadyToCharge => .ReadyToCharge, ())

def input : Event → Input
  | .AddressVerified => .AddressVerified
  | .PaymentVerified => .PaymentVerified

def effect : Action → Effect
  | .OpenCheckout => .OpenCheckout
  | .BeginValidation => .BeginValidation
  | .CheckAddress => .CheckAddress
  | .CheckPayment => .CheckPayment
  | .RecordPayment => .RecordPayment
  | .MarkValidated => .MarkValidated
  | .CloseValidation => .CloseValidation
  | .ApproveOrder => .ApproveOrder
  | .NotifyReady => .NotifyReady

def startup : Prop :=
  (config startResult.state, startResult.actions.toList.map effect) = workflow.start rank decreasing ∧
  initialState = startResult.state ∧ workflow.micro ⟨config initialState, false⟩ = none

/-- Each extracted row exposes only a stable boundary and the exact action list of the macrostep. -/
def macrostepAgreement : Prop := ∀ s e,
  let first := workflow.dispatch (config s) (input e)
  let result := stepResult s e
  let boundary : CompletionChart.Internal Leaf CheckoutChart.Node 0 := ⟨config result.state, false⟩
  enabled s e = (chart.selectHandler (config s).1 (.input (input e))).isSome ∧
  ∃ tail, workflow.Settles first.1 boundary tail ∧ workflow.micro boundary = none ∧
    result.actions.toList.map effect = first.2 ++ tail ∧
    ∀ other actions, workflow.Settles first.1 other actions → boundary = other ∧ tail = actions

end CheckoutContract

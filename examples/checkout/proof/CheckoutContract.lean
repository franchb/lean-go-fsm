import Checkout

namespace CheckoutContract
open LeanGoFsm Checkout CheckoutChart

def config (s : State) : Statechart.Config Leaf CheckoutChart.Node 0 :=
  (match s with
    | .CheckingAddress => .CheckingAddress
    | .CheckingPayment => .CheckingPayment
    | .ReadyToCharge => .ReadyToCharge
    | .Canceled => .Canceled, ())

def input : Event → Input
  | .AddressVerified => .AddressVerified
  | .PaymentVerified => .PaymentVerified
  | .VerifyAndAudit => .VerifyAndAudit
  | .Cancel => .Cancel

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
  | .AuditA => .AuditA | .AuditB => .AuditB | .AuditC => .AuditC | .CancelOrder => .CancelOrder

def startup : Prop :=
  let result := (config startResult.state, startResult.actions.toList.map effect)
  result = checkout.start queueRank queue_decreases ∧ initialState = startResult.state ∧
    checkout.Outcome (workflow.start rank decreasing) result

/-- The extracted step agrees with an external rule followed by completion,
automatic transitions and a FIFO of internal deliveries, all before returning. -/
def macrostepAgreement : Prop := ∀ s e,
  let signal : Signal := .inl (input e)
  let result := stepResult s e
  enabled s e = (chart.selectHandler (config s).1 (.input signal)).isSome ∧
  ∃ next ops, checkout.Burst (config s) signal next ops ∧
    checkout.Outcome (next, ops) (config result.state, result.actions.toList.map effect)

def auditBeforeCancel : Prop :=
  Instruction.events (checkout.burst (config .CheckingPayment) (.inl .VerifyAndAudit)).2 = [.A, .B] ∧
  Instruction.events (checkout.burst (config .ReadyToCharge) (.inr .A)).2 = [.C] ∧
  step .CheckingPayment .VerifyAndAudit = (.ReadyToCharge,
    [.RecordPayment, .MarkValidated, .CloseValidation, .ApproveOrder, .NotifyReady, .AuditA, .AuditB, .AuditC]) ∧
  step .ReadyToCharge .Cancel = (.Canceled, [.CancelOrder])

end CheckoutContract

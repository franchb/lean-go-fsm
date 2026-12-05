import LeanGoFsm.Raised

namespace CheckoutChart
open LeanGoFsm

inductive Leaf where | Initializing | CheckingAddress | CheckingPayment | ValidationDone | Approved | ReadyToCharge | Canceled
  deriving DecidableEq, Repr
inductive Node where | Initializing | Validating | CheckingAddress | CheckingPayment | ValidationDone | Approved | ReadyToCharge | Canceled
  deriving DecidableEq, Repr
inductive Input where | AddressVerified | PaymentVerified | VerifyAndAudit | Cancel
  deriving DecidableEq, Repr
inductive Audit where | A | B | C
  deriving DecidableEq, Repr
inductive Effect where
  | OpenCheckout | BeginValidation | CheckAddress | CheckPayment | RecordPayment
  | MarkValidated | CloseValidation | ApproveOrder | NotifyReady | AuditA | AuditB | AuditC | CancelOrder
  deriving DecidableEq, Repr

instance : Fintype Leaf := ⟨[.Initializing, .CheckingAddress, .CheckingPayment, .ValidationDone, .Approved, .ReadyToCharge, .Canceled],
  by intro l; cases l <;> decide⟩
instance : Fintype Node := ⟨[.Initializing, .Validating, .CheckingAddress, .CheckingPayment, .ValidationDone, .Approved, .ReadyToCharge, .Canceled],
  by intro n; cases n <;> decide⟩
instance : Fintype Input := ⟨[.AddressVerified, .PaymentVerified, .VerifyAndAudit, .Cancel], by intro e; cases e <;> decide⟩
instance : Fintype Effect := ⟨[.OpenCheckout, .BeginValidation, .CheckAddress, .CheckPayment, .RecordPayment,
  .MarkValidated, .CloseValidation, .ApproveOrder, .NotifyReady, .AuditA, .AuditB, .AuditC, .CancelOrder], by intro a; cases a <;> decide⟩

abbrev Op := Instruction Audit Effect
abbrev Signal := Sum Input Audit

def chart : Statechart Leaf Node (Trigger Signal) Op 0 where
  initial := .Initializing
  path
    | .Initializing => [.Initializing]
    | .CheckingAddress => [.Validating, .CheckingAddress]
    | .CheckingPayment => [.Validating, .CheckingPayment]
    | .ValidationDone => [.Validating, .ValidationDone]
    | .Approved => [.Approved]
    | .ReadyToCharge => [.ReadyToCharge]
    | .Canceled => [.Canceled]
  initialLeaf
    | .Initializing => .Initializing
    | .Validating | .CheckingAddress => .CheckingAddress
    | .CheckingPayment => .CheckingPayment
    | .ValidationDone => .ValidationDone
    | .Approved => .Approved
    | .ReadyToCharge => .ReadyToCharge
    | .Canceled => .Canceled
  slot _ := none
  entry
    | .Initializing => [.emit .OpenCheckout]
    | .Validating => [.emit .BeginValidation]
    | .CheckingAddress => [.emit .CheckAddress]
    | .CheckingPayment => [.emit .CheckPayment]
    | .ValidationDone => [.emit .MarkValidated]
    | .ReadyToCharge => [.emit .NotifyReady]
    | .Approved | .Canceled => []
  exitActions | .Validating => [.emit .CloseValidation] | _ => []
  handle
    | .Initializing, .always => some (.external (.direct .Validating) [])
    | .CheckingAddress, .input (.inl .AddressVerified) => some (.external (.direct .CheckingPayment) [])
    | .CheckingPayment, .input (.inl .PaymentVerified) => some (.external (.direct .ValidationDone) [.emit .RecordPayment])
    | .CheckingPayment, .input (.inl .VerifyAndAudit) =>
      some (.external (.direct .ValidationDone) [.emit .RecordPayment, .raise .A, .raise .B])
    | .ReadyToCharge, .input (.inr .A) => some (.stay [.emit .AuditA, .raise .C])
    | .ReadyToCharge, .input (.inr .B) => some (.stay [.emit .AuditB])
    | .ReadyToCharge, .input (.inr .C) => some (.stay [.emit .AuditC])
    | .ReadyToCharge, .input (.inl .Cancel) => some (.external (.direct .Canceled) [.emit .CancelOrder])
    | .Validating, .done => some (.external (.direct .Approved) [.emit .ApproveOrder])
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

def workflow : CompletionChart Leaf Node Signal Op 0 := ⟨chart, (· == .ValidationDone)⟩

def rank (i : CompletionChart.Internal Leaf Node 0) : Nat :=
  (match i.config.1 with | .Initializing | .Approved => 1 | .ValidationDone => 2 | _ => 0) +
    (if i.pending then 1 else 0)

theorem decreasing : workflow.Decreases rank := by
  rintro ⟨⟨leaf, memory⟩, pending⟩
  cases memory; cases leaf <;> cases pending <;> decide +kernel

def checkout : RaisedChart Leaf Node Input Audit Effect 0 := ⟨workflow, rank, decreasing⟩

-- Popping A may append C. B and C cannot append any event.
def cost : Audit → Nat | .A => 2 | .B | .C => 1

def queueRank (_ : Statechart.Config Leaf Node 0) (queue : List Audit) : Nat :=
  (queue.map cost).sum

theorem queue_decreases : checkout.Decreases queueRank := by
  have spent (leaf : Leaf) (event : Audit) :
      ((Instruction.events (checkout.burst (leaf, ()) (.inr event)).2).map cost).sum < cost event := by
    cases leaf <;> cases event <;> decide +kernel
  rintro ⟨leaf, memory⟩ event rest
  cases memory
  have less := spent leaf event
  simp only [queueRank, List.map_append, List.sum_append, List.map_cons, List.sum_cons]
  rw [Nat.add_comm (cost event)]
  exact Nat.add_lt_add_left less _

private def shortName [Repr T] (x : T) := ((reprStr x).splitOn ".").getLast!

def table := checkout.table wellFormed queueRank queue_decreases (fun s => shortName s.1) shortName shortName

end CheckoutChart

import OrderContract

namespace OrderProofs
open Order OrderContract

private theorem enteringShipped (s : State) (e : Event) :
    (step s e).1 = .Shipped → s = .Paid ∨ s = .Shipped := by
  cases s <;> cases e <;> decide

private theorem paidInPast (s : State) (es : List Event) (h : s ≠ .Shipped)
    (last : (machine.runFrom s es).1 = .Shipped) : .Paid ∈ beforeStates s es := by
  induction es generalizing s with
  | nil => exact False.elim (h last)
  | cons e es ih =>
    by_cases next : (step s e).1 = .Shipped
    · exact List.mem_cons.mpr (.inl ((enteringShipped s e next).resolve_right h).symm)
    · exact List.mem_cons_of_mem _ (ih _ next last)

theorem no_shipped_without_paid : shippedAfterPaid := fun es => paidInPast _ es (by decide)
theorem refund_only_after_charge : refundAfterCharge := by unfold refundAfterCharge; decide +kernel
theorem cancel_terminal_in_two : cancelTerminates := by
  intro s _; cases s <;> decide +kernel
theorem bounded_terminal : boundedTermination := by unfold boundedTermination; decide +kernel
theorem step_total : total := fun s e => ⟨_, _, (Prod.eta (step s e)).symm⟩

theorem mailbox_is_serial : mailboxPrefix := fun h => LeanGoFsm.Mailbox.serial_prefix machine h

theorem mailbox_closes_on_terminal : mailboxCloses := fun s pre e post h closes =>
  LeanGoFsm.Mailbox.first_terminal_partition step terminal s pre e post h closes

theorem cancel_closes_mailbox : cancelClosesMailbox := by
  refine ⟨fun post => ?_, fun s cmds final => ?_⟩
  · exact (LeanGoFsm.Mailbox.first_terminal_partition step terminal .Created [] .Cancel post
      trivial (by decide)).trans rfl
  · rw [final]; exact LeanGoFsm.Mailbox.closed_drain step terminal s cmds

theorem failed_cancel_stays_open : failedCancelStaysOpen := by
  intro post; rfl

end OrderProofs

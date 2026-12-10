import Order
import LeanGoFsm.Properties
import LeanGoFsm.Mailbox

namespace OrderContract
open Order

def beforeStates (s : State) : List Event → List State
  | [] => []
  | e :: es => s :: beforeStates (step s e).1 es

def terminal (s : State) := s == .Delivered || s == .Cancelled

def shippedAfterPaid : Prop := ∀ es, (machine.run es).1 = .Shipped →
    .Paid ∈ beforeStates machine.init es

def refundAfterCharge := machine.precedes .Charge .Refund

def cancelTerminates : Prop := ∀ s, machine.Reachable s →
    terminal (machine.runFrom s [.Cancel, .Cancel]).1 = true

def boundedTermination := machine.bounded_reach terminal 2

def total : Prop := ∀ s e, ∃ t as, step s e = (t, as)

def mailboxPrefix : Prop := ∀ {initial s : State} {admitted pending : List Event}
    {replies : List (LeanGoFsm.Mailbox.Reply State Event Action)},
  LeanGoFsm.Mailbox.Execution step initial admitted pending s replies →
    replies.map LeanGoFsm.Mailbox.Reply.event ++ pending = admitted ∧
    (s, replies.flatMap LeanGoFsm.Mailbox.Reply.actions) =
      machine.runFrom initial (replies.filterMap LeanGoFsm.Mailbox.Reply.committedEvent)

open LeanGoFsm.Mailbox in
/-- With Delivered and Cancelled declared final, receipts split at the first
successfully saved command that reaches one. Later commands are closed with
that state and no actions. -/
def mailboxCloses : Prop := ∀ (s : State) (pre : List (Event × Bool)) (e : Event) post,
  OpenThrough step terminal s pre → terminal (step (openState step s pre) e).1 = true →
  drain step terminal false s (pre ++ (e, true) :: post) =
    drain step terminal false s pre ++
      (⟨.committed, (step (openState step s pre) e).1, (step (openState step s pre) e).2, true⟩ ::
        post.map fun _ => ⟨.closed, (step (openState step s pre) e).1, [], true⟩)

open LeanGoFsm.Mailbox in
/-- Cancelling a new order closes its mailbox after one CloseOrder. A mailbox
restored in a final state is closed before any command. -/
def cancelClosesMailbox : Prop := (∀ post : List (Event × Bool),
  drain step terminal false .Created ((.Cancel, true) :: post) =
    ⟨.committed, .Cancelled, [.CloseOrder], true⟩ :: post.map fun _ => ⟨.closed, .Cancelled, [], true⟩) ∧
  ∀ s (cmds : List (Event × Bool)), terminal s = true →
    drain step terminal (terminal s) s cmds = cmds.map fun _ => ⟨.closed, s, [], true⟩

open LeanGoFsm.Mailbox in
/-- A failed Cancel save leaves the order open, so a following Pay still charges. -/
def failedCancelStaysOpen : Prop := ∀ post : List (Event × Bool),
  drain step terminal false .Created ((.Cancel, false) :: (.Pay, true) :: post) =
    ⟨.failed, .Created, [], false⟩ :: ⟨.committed, .Paid, [.Charge], false⟩ ::
      drain step terminal false .Paid post

end OrderContract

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

end OrderContract

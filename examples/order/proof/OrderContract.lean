import Order
import LeanGoFsm.Properties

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

end OrderContract

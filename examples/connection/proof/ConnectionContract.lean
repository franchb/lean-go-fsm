import Connection
import LeanGoFsm.Properties

namespace ConnectionContract
open Connection

def noDoubleOpen : Prop := ∀ es, (machine.trace es).count .Open ≤ 1
def closeReachable := machine.bounded_reach (· == .Closed) 2
def closeTerminates : Prop := ∀ s, machine.Reachable s →
    (machine.runFrom s [.Close, .Close]).1 = .Closed

end ConnectionContract

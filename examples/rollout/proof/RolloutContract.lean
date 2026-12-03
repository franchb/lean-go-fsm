import Rollout

namespace RolloutContract
open Rollout RolloutModel

def pair : State → Pair
  | .NeitherReady => (.Down, .Down) | .ContainersOnly => (.Up, .Down)
  | .TargetOnly => (.Down, .Up) | .BothReady => (.Up, .Up)
def route : Event → Signal
  | .ContainersReady => .inl .Positive | .ContainersNotReady => .inl .Negative
  | .TargetHealthy => .inr .Positive | .TargetUnhealthy => .inr .Negative
def owner : Action → Effect
  | .ContainersChanged => .inl .Changed | .TargetChanged => .inr .Changed

def runAgreement : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  (pair t, out.map owner) = model.runFrom (pair s) (es.map route)

def containerProjection : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  ((pair t).1, (out.map owner).filterMap Sum.getLeft?) =
    Condition.machine.runFrom (pair s).1 ((es.map route).filterMap Sum.getLeft?)

def targetProjection : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  ((pair t).2, (out.map owner).filterMap Sum.getRight?) =
    Condition.machine.runFrom (pair s).2 ((es.map route).filterMap Sum.getRight?)

def readiness : Prop := ∀ s, inState s .BothReady = true ↔
  (pair s).1 = .Up ∧ (pair s).2 = .Up

def initialAgreement : Prop := pair initialState = model.init
end RolloutContract

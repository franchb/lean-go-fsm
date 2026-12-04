import Rollout

namespace RolloutContract
open LeanGoFsm Rollout RolloutModel

def pair : State → Pair
  | .NeitherReady => (.Down, .Down) | .ContainersOnly => (.Up, .Down)
  | .TargetOnly => (.Down, .Up) | .BothReady => (.Up, .Up)
def route : Event → Signal
  | .ContainersReady => .inl .Positive | .ContainersNotReady => .inl .Negative
  | .TargetHealthy => .inr .Positive | .TargetUnhealthy => .inr .Negative
def owner : Action → Effect
  | .ContainersChanged => .inl (.inl .Changed) | .TargetChanged => .inl (.inr .Changed)
  | .BecameReady => .inr .becameTrue | .LostReady => .inr .becameFalse

def componentAction : ComponentEffect → Action
  | .inl .Changed => .ContainersChanged | .inr .Changed => .TargetChanged
def readinessAction : PredicateChange → Action
  | .becameTrue => .BecameReady | .becameFalse => .LostReady

def runAgreement : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  (pair t, out.map owner) = model.runFrom (pair s) (es.map route)

def baseAgreement : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  (pair t, (out.map owner).filterMap Sum.getLeft?) = base.runFrom (pair s) (es.map route)

def readinessChanges : Prop := ∀ s es,
  ((machine.runFrom s es).2.map owner).filterMap Sum.getRight? =
    base.predicateChanges ready (pair s) (es.map route)

def crossingOrder : Prop := ∀ s e,
  let (t, out) := step s e
  out = (base.step (pair s) (route e)).2.map componentAction ++
    (PredicateChange.between (inState s .BothReady) (inState t .BothReady)).map readinessAction

def containerProjection : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  ((pair t).1, ((out.map owner).filterMap Sum.getLeft?).filterMap Sum.getLeft?) =
    Condition.machine.runFrom (pair s).1 ((es.map route).filterMap Sum.getLeft?)

def targetProjection : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  ((pair t).2, ((out.map owner).filterMap Sum.getLeft?).filterMap Sum.getRight?) =
    Condition.machine.runFrom (pair s).2 ((es.map route).filterMap Sum.getRight?)

def readiness : Prop := ∀ s, inState s .BothReady = true ↔
  (pair s).1 = .Up ∧ (pair s).2 = .Up

def initialAgreement : Prop := pair initialState = model.init
end RolloutContract

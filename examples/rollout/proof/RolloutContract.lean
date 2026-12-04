import Rollout

namespace RolloutContract
open LeanGoFsm Rollout RolloutModel

def pair : State → Pair
  | .NeitherReady => (.Down, .Down) | .ContainersOnly => (.Up, .Down)
  | .TargetOnly => (.Down, .Up) | .BothReady => (.Up, .Up)
def route : Event → Signal
  | .ContainersReady => .containers true | .ContainersNotReady => .containers false
  | .TargetHealthy => .target true | .TargetUnhealthy => .target false
  | .ObserveNeitherReady => .observed false false | .ObserveContainersOnly => .observed true false
  | .ObserveTargetOnly => .observed false true | .ObserveBothReady => .observed true true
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
    Condition.machine.runFrom (pair s).1 (((es.map route).map toContainers).filter (· != .Unobserved))

def targetProjection : Prop := ∀ s es,
  let (t, out) := machine.runFrom s es
  ((pair t).2, ((out.map owner).filterMap Sum.getLeft?).filterMap Sum.getRight?) =
    Condition.machine.runFrom (pair s).2 (((es.map route).map toTarget).filter (· != .Unobserved))

def observe (containers target : Bool) : Event :=
  match containers, target with
  | false, false => .ObserveNeitherReady | true, false => .ObserveContainersOnly
  | false, true => .ObserveTargetOnly | true, true => .ObserveBothReady

/-- The expected state and outputs depend only on the previous pair and the two readings. -/
def wholeObservation : Prop := ∀ s c t,
  let before := pair s
  let (next, out) := step s (observe c t)
  pair next = (if c then .Up else .Down, if t then .Up else .Down) ∧
    out = (if (before.1 == .Up) == c then [] else [.ContainersChanged]) ++
          (if (before.2 == .Up) == t then [] else [.TargetChanged]) ++
          (PredicateChange.between (ready before) (c && t)).map readinessAction

def readiness : Prop := ∀ s, inState s .BothReady = true ↔
  (pair s).1 = .Up ∧ (pair s).2 = .Up

def initialAgreement : Prop := pair initialState = model.init
end RolloutContract

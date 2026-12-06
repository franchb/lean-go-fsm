import Rollout

namespace RolloutContract
open LeanGoFsm Rollout RolloutModel RolloutRegions

def active : Pair → State
  | (.Down, .Down) => .NeitherReady | (.Up, .Down) => .ContainersOnly
  | (.Down, .Up) => .TargetOnly | (.Up, .Up) => .BothReady

def publicState : Option Pair → State
  | some p => active p
  | none => .Aborted

def sample : Signal → Event
  | .containers true => .ContainersReady | .containers false => .ContainersNotReady
  | .target true => .TargetHealthy | .target false => .TargetUnhealthy
  | .observed false false => .ObserveNeitherReady | .observed true false => .ObserveContainersOnly
  | .observed false true => .ObserveTargetOnly | .observed true true => .ObserveBothReady

def publicEvent : Observation → Event
  | .sample s => sample s
  | .review false => .ReviewHealthyTarget
  | .review true => .ReviewHealthyTargetAndAbort

def componentAction : ComponentEffect → Action
  | .inl .Changed => .ContainersChanged | .inr .Changed => .TargetChanged

def readinessAction : PredicateChange → Action
  | .becameTrue => .BecameReady | .becameFalse => .LostReady

def productAction : Effect → Action := Sum.elim componentAction readinessAction

def publicAction : Output → Action
  | .inl a => productAction a
  | .inr .exitContainers => .ExitContainers | .inr .exitTarget => .ExitTarget
  | .inr .exitMonitoring => .ExitMonitoring | .inr .abortRollout => .AbortRollout
  | .inr .promote => .Promote

def component? : Action → Option ComponentEffect
  | .ContainersChanged => some (.inl .Changed)
  | .TargetChanged => some (.inr .Changed)
  | _ => none

def crossing? : Action → Option PredicateChange
  | .BecameReady => some .becameTrue | .LostReady => some .becameFalse | _ => none

def initialAgreement : Prop := initialState = active model.init

/-- The eight original observations retain the product's state and entire action trace. -/
def runAgreement : Prop := ∀ (p : Pair) (es : List Signal),
  let result := model.runFrom p es
  machine.runFrom (active p) (es.map sample) = (active result.1, result.2.map productAction)

def baseAgreement : Prop := ∀ (p : Pair) (es : List Signal),
  let (s, out) := machine.runFrom (active p) (es.map sample)
  s = active (base.runFrom p es).1 ∧ out.filterMap component? = (base.runFrom p es).2

def readinessChanges : Prop := ∀ (p : Pair) (es : List Signal),
  ((machine.runFrom (active p) (es.map sample)).2.filterMap crossing?) = base.predicateChanges ready p es

def crossingOrder : Prop := ∀ p e,
  let (t, out) := base.step p e
  (step (active p) (sample e)).2 = out.map componentAction ++
    (PredicateChange.between (ready p) (ready t)).map readinessAction

def projection (region : Region) : Prop := ∀ (p : Pair) (es : List Signal),
  let (s, actions) := machine.runFrom (active p) (es.map sample)
  let (route, before, project, leaf) := match region with
    | .containers => (toContainers, p.1, Sum.getLeft?, Node.ContainersUp)
    | .target => (toTarget, p.2, Sum.getRight?, Node.TargetUp)
  let (after, out) := Condition.machine.runFrom before ((es.map route).filter (· != .Unobserved))
  inState s leaf = (after == .Up) ∧ (actions.filterMap component?).filterMap project = out

def containerProjection := projection .containers
def targetProjection := projection .target

def wholeObservation : Prop := ∀ p c t,
  step (active p) (sample (.observed c t)) =
    (active (if c then .Up else .Down, if t then .Up else .Down),
     (if (p.1 == .Up) == c then [] else [.ContainersChanged]) ++
     (if (p.2 == .Up) == t then [] else [.TargetChanged]) ++
     (PredicateChange.between (ready p) (c && t)).map readinessAction)

def readiness : Prop := ∀ s, inState s .BothReady = (inState s .ContainersUp && inState s .TargetUp)

/-- Compare the public step, including all ordered actions, with any region traversal. -/
def traversalAgreement : Prop := ∀ (order : List Region), order.Perm traversal → ∀ s o,
  let (t, out) := dispatch order s o
  step (publicState s) (publicEvent o) = (publicState t, out.map publicAction)

def disjointExits : Prop := ∀ order p o,
  (winners order p o).Pairwise (fun t u => ∀ n ∈ exits p u, n ∉ exits p t)

def legal (s : State) : Prop :=
  inState s .Aborted = (s == .Aborted) ∧
  inState s .Monitoring = !inState s .Aborted ∧
  (inState s .ContainersUp || inState s .ContainersDown) = inState s .Monitoring ∧
  (inState s .TargetUp || inState s .TargetDown) = inState s .Monitoring ∧
  (inState s .ContainersUp && inState s .ContainersDown) = false ∧
  (inState s .TargetUp && inState s .TargetDown) = false

def legalStep : Prop := ∀ s e, legal (step s e).1

def abortWins : Prop := ∀ p, step (active p) .ReviewHealthyTargetAndAbort =
  (.Aborted, [.ExitContainers, .ExitTarget, .ExitMonitoring, .AbortRollout])

/-- Both guards hold before arbitration on a restored containers-only rollout. -/
def competingReview : Prop :=
  let p : Pair := (.Up, .Down)
  traversal.flatMap (offers p (.review true)) = [.abort, .updateTarget] ∧
  winners traversal p (.review true) = [.abort] ∧
  step (active p) .ReviewHealthyTarget = (.BothReady, [.TargetChanged, .BecameReady, .Promote])

def publicHandler : Transition → Handler
  | .abort => .Abort | .updateTarget => .UpdateTarget | .updateContainers => .UpdateContainers

def publicNode : Site → Node
  | .monitoring => .Monitoring
  | .containers .Up => .ContainersUp | .containers .Down => .ContainersDown
  | .target .Up => .TargetUp | .target .Down => .TargetDown

def publicPhase : Explanation.Phase → Phase
  | .Exit => .Exit | .Entry => .Entry | .Transition => .Transition | .Predicate => .Predicate

/-- Erase provenance from the extracted diagnostic root, including unhandled events. -/
def explanationErases : Prop := ∀ s e,
  let r := explainResult s e
  (r.state, r.emissions.toList.map Prod.fst) = step s e

/-- Compare the reported handlers and emission origins with priority resolution and
commit on the active regions. The terminal rollout has no candidates or effects. -/
def explanationAgreement : Prop := (∀ p o,
  let r := explainResult (active p) (publicEvent o)
  r.decisions.toList = (decisions p o).map (Regions.Decision.map publicHandler publicNode) ∧
  r.emissions.toList = (commitWithOrigins p o (winners traversal p o)).2.map
    (fun (a, ph) => (publicAction a, publicPhase ph))) ∧
  ∀ e, (explainResult .Aborted e).decisions.toList = [] ∧ (explainResult .Aborted e).emissions.toList = []

def publicExits (p : Pair) (handler : Handler) : List Node :=
  (exits p (match handler with
    | .Abort => .abort | .UpdateTarget => .updateTarget | .UpdateContainers => .updateContainers)).map publicNode

def conflictWitnesses : Prop := ∀ p o, Regions.Witnessed (publicExits p) []
  (explainResult (active p) (publicEvent o)).decisions.toList

end RolloutContract

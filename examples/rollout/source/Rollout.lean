import RolloutProduct
import LeanGoFsm.Explanation

namespace RolloutRegions
open LeanGoFsm RolloutModel

/-- A review observes a healthy target and requests promotion on a readiness crossing.
The same observation can carry an abort from the container safety monitor. -/
inductive Observation where
  | sample (signal : Signal)
  | review (abortRequested : Bool)
  deriving DecidableEq

instance : Fintype Observation where
  elems := Fintype.elems.map .sample ++ [.review false, .review true]
  complete o := by cases o with
    | sample s => simp [Fintype.complete s]
    | review b => cases b <;> simp

def observationName : Observation → String
  | .sample s => signal s
  | .review false => "ReviewHealthyTarget"
  | .review true => "ReviewHealthyTargetAndAbort"

def readings : Observation → Signal
  | .sample s => s
  | .review _ => .target true

inductive Region where | containers | target deriving DecidableEq
inductive Transition where | abort | updateContainers | updateTarget deriving DecidableEq
inductive Site where
  | containers (state : Condition.State)
  | target (state : Condition.State)
  | monitoring
  deriving DecidableEq

def exits (p : Pair) : Transition → List Site
  | .abort => [.containers p.1, .target p.2, .monitoring]
  | .updateContainers => [.containers p.1]
  | .updateTarget => [.target p.2]

def offers (p : Pair) (o : Observation) : Region → List Transition
  | .containers =>
    (if o == .review true then [.abort] else []) ++
    (if Condition.enabled p.1 (toContainers (readings o)) then [.updateContainers] else [])
  | .target => if Condition.enabled p.2 (toTarget (readings o)) then [.updateTarget] else []

def priority : List Transition := [.abort, .updateTarget, .updateContainers]
def traversal : List Region := [.containers, .target]

def winners (order : List Region) (p : Pair) (o : Observation) :=
  Regions.resolve (exits p) priority (order.flatMap (offers p o))

inductive Command where
  | exitContainers | exitTarget | exitMonitoring | abortRollout | promote
  deriving DecidableEq

instance : Fintype Command :=
  ⟨[.exitContainers, .exitTarget, .exitMonitoring, .abortRollout, .promote], by intro c; cases c <;> decide⟩

abbrev Output := Effect ⊕ Command

def outputName : Output → String
  | .inl a => effect a
  | .inr .exitContainers => "ExitContainers" | .inr .exitTarget => "ExitTarget"
  | .inr .exitMonitoring => "ExitMonitoring" | .inr .abortRollout => "AbortRollout"
  | .inr .promote => "Promote"

def exitAction : Site → Command
  | .containers _ => .exitContainers | .target _ => .exitTarget | .monitoring => .exitMonitoring

/-- Both regions run from the same pre-step pair. Commit in declaration order, then
publish the readiness crossing and any promotion it enables. -/
def commitWithOrigins (p : Pair) (o : Observation) (selected : List Transition) :
    Option Pair × List (Output × Explanation.Phase) := Id.run do
  if selected.contains .abort then
    return (none, ((exits p .abort).map (fun n => (.inr (exitAction n), .Exit))) ++ [(.inr .abortRollout, .Transition)])
  let s := readings o
  let (c, cs) := if selected.contains .updateContainers then Condition.step p.1 (toContainers s) else (p.1, [])
  let (t, ts) := if selected.contains .updateTarget then Condition.step p.2 (toTarget s) else (p.2, [])
  let next := (c, t)
  let changes := PredicateChange.between (ready p) (ready next)
  let promotion := match o with
    | .review _ => if changes.contains .becameTrue then [(.inr .promote, .Transition)] else []
    | .sample _ => []
  return (some next, cs.map (fun a => (.inl (.inl (.inl a)), .Transition)) ++
    ts.map (fun a => (.inl (.inl (.inr a)), .Transition)) ++
    changes.map (fun a => (.inl (.inr a), .Predicate)) ++ promotion)

def commit (p : Pair) (o : Observation) (selected : List Transition) : Option Pair × List Output :=
  let (next, emissions) := commitWithOrigins p o selected
  (next, emissions.map Prod.fst)

def dispatch (order : List Region) : Option Pair → Observation → Option Pair × List Output
  | none, _ => (none, [])
  | some p, o => commit p o (winners order p o)

def configs : List (Option Pair) := (Fintype.elems (α := Pair)).map some ++ [none]

def stateName : Option Pair → String
  | some p => configuration p
  | none => "Aborted"

def table := FlatTable.ofSteps configs (some model.init, [])
  (fun s o => s.any fun p => !(winners traversal p o).isEmpty)
  (dispatch traversal) stateName observationName outputName

def siteName : Site → String
  | .monitoring => "Monitoring"
  | .containers .Up => "ContainersUp" | .containers .Down => "ContainersDown"
  | .target .Up => "TargetUp" | .target .Down => "TargetDown"

def containerLeaf (p : Pair) := siteName (.containers p.1)
def targetLeaf (p : Pair) := siteName (.target p.2)

def nodes : DSL.NodePaths :=
  ⟨configs.map stateName ++ ["Monitoring", "ContainersUp", "ContainersDown", "TargetUp", "TargetDown"],
   configs.map fun s => (stateName s, match s with
     | none => ["Aborted"]
     | some p => [configuration p, "Monitoring", containerLeaf p, targetLeaf p])⟩

def handlerName : Transition → String
  | .abort => "Abort" | .updateContainers => "UpdateContainers" | .updateTarget => "UpdateTarget"

def decisions (p : Pair) (o : Observation) :=
  Regions.explain (exits p) priority (traversal.flatMap (offers p o))

def explanationRows : List Explanation.Row := configs.flatMap fun state =>
  (Fintype.elems (α := Observation)).map fun o =>
    match state with
    | none => ⟨"Aborted", observationName o, "Aborted", [], []⟩
    | some p =>
      let ds := decisions p o
      let (next, emissions) := commitWithOrigins p o (ds.filterMap Regions.Decision.winner?)
      ⟨stateName state, observationName o, stateName next, ds.map (Regions.Decision.map handlerName siteName),
        emissions.map fun (a, ph) => (outputName a, ph)⟩
end RolloutRegions

specialize_fsm Rollout from RolloutRegions.table with_nodes RolloutRegions.nodes

specialize_explanations Rollout handlers [Abort, UpdateTarget, UpdateContainers] from RolloutRegions.explanationRows

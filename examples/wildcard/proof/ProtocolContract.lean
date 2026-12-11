import Protocol

namespace ProtocolContract
open LeanGoFsm Protocol

/-- In the root-to-leaf path, the owner declares the rule and every deeper node declines. -/
def Nearest {N E A} (decl : N → E → Option (Transition N A)) (path : List N)
    (e : E) (owner : N) (rule : Transition N A) : Prop :=
  ∃ above below, path = above ++ owner :: below ∧ decl owner e = some rule ∧
    ∀ node ∈ below, decl node e = none

/-- Even when a deeper wildcard is eligible, the nearest eligible named handler wins.
Its declaring owner determines the transition domain and lifecycle. -/
def exactPrecedence : Prop := ∀ (L N E A : Type) [DecidableEq N] k (c : Statechart L N E A k)
    (s : Statechart.Config L N k) e owner rule,
    Nearest c.handle (c.path s.1) e owner rule →
    c.selectHandler s.1 e = some (owner, rule) ∧ c.step s e = c.applyRule s owner rule

/-- A named targetless stay accepts the input even when it has no observable effects. -/
def silentExact : Prop := ∀ (L N E A : Type) [DecidableEq N] k (c : Statechart L N E A k)
    (s : Statechart.Config L N k) e owner, Nearest c.handle (c.path s.1) e owner (.stay []) →
    (c.selectHandler s.1 e).isSome = true ∧ c.step s e = (s, [])

/-- Once every named declaration declines, the deepest eligible wildcard executes from its owner. -/
def nearestWildcard : Prop := ∀ (L N E A : Type) [DecidableEq N] k (c : Statechart L N E A k)
    (s : Statechart.Config L N k) e fallback owner rule,
    (∀ n ∈ c.path s.1, c.handle n e = none) →
    c.wildcard = some fallback → Nearest fallback (c.path s.1) e owner rule →
    c.selectHandler s.1 e = some (owner, rule) ∧ c.step s e = c.applyRule s owner rule

/-- When both families decline, dispatch refuses and preserves the leaf, history, and effect trace. -/
def completeRefusal : Prop := ∀ (L N E A : Type) [DecidableEq N] k (c : Statechart L N E A k)
    (s : Statechart.Config L N k) e, (∀ n ∈ c.path s.1, c.handle n e = none) →
    (∀ fallback, c.wildcard = some fallback → ∀ n ∈ c.path s.1, fallback n e = none) →
    c.selectHandler s.1 e = none ∧ c.step s e = (s, [])

/-- The exact-only reference collects every eligible named declaration in path order
and executes the last one. On a miss it keeps the complete configuration. -/
def exactStep [DecidableEq N] (c : Statechart L N E A k) (s : Statechart.Config L N k) (e : E) :=
  let candidates := (c.path s.1).filterMap fun n => (c.handle n e).map (n, ·)
  match candidates.getLast? with
  | none => (s, [])
  | some (owner, rule) => c.applyRule s owner rule

def exactRun [DecidableEq N] (c : Statechart L N E A k) (s : Statechart.Config L N k) :
    List E → Statechart.Config L N k × List A
  | [] => (s, [])
  | e :: rest =>
    let (next, now) := exactStep c s e
    let (last, later) := exactRun c next rest
    (last, now ++ later)

/-- Charts without wildcard declarations retain the exact-only configuration and ordered
action trace from every starting configuration and finite event sequence. -/
def conservative : Prop := ∀ (L N E A : Type) [DecidableEq N] k (c : Statechart L N E A k),
    c.wildcard = none → ∀ s es, c.runFrom s es = exactRun c s es

def config : State → Statechart.Config ProtocolChart.Leaf ProtocolChart.Node 0
  | .Open => (.Open, ()) | .Cancelled => (.Cancelled, ())
  | .Quarantine => (.Quarantine, ()) | .Audit => (.Audit, ())

def signal : Event → ProtocolChart.Signal
  | .Cancel => .Cancel | .Guarded => .Guarded | .Other => .Other
  | .Outer => .Outer | .Unknown => .Unknown | .Ping => .Ping

def effect : Action → ProtocolChart.Effect
  | .ExitOpen => .ExitOpen | .ExitSession => .ExitSession | .Cancel => .Cancel
  | .Quarantine => .Quarantine | .Audit => .Audit | .EnterCancelled => .EnterCancelled
  | .EnterQuarantine => .EnterQuarantine | .EnterAudit => .EnterAudit

/-- Each specialized public input agrees with the chart on acceptance and the complete step result. -/
def specializedStep : Prop := ∀ s e,
  let result := stepResult s e
  enabled s e = (ProtocolChart.chart.selectHandler (config s).1 (signal e)).isSome ∧
  (config result.state, result.actions.toList.map effect) = ProtocolChart.chart.step (config s) (signal e)

/-- The specialized startup and every finite public run preserve state and ordered lifecycle effects. -/
def specializedTrace : Prop :=
  (config startResult.state, startResult.actions.toList.map effect) = ProtocolChart.chart.start ∧
  ∀ s es, (config (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    ProtocolChart.chart.runFrom (config s) (es.map signal)

end ProtocolContract

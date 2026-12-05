import LeanGoFsm.DSL
import LeanGoFsm.Statechart
import Lean.Elab.Eval

namespace LeanGoFsm

structure FlatRow where
  source : String
  event : String
  target : String
  actions : List String
  deriving Inhabited

/-- A named, finite table for the extraction DSL. Names are also persisted state IDs. -/
structure FlatTable where
  states : List String
  events : List String
  actions : List String
  initial : String
  startup : List String
  rows : List FlatRow
  deriving Inhabited

/-- Build named public rows from the configurations visible between dispatches. -/
def FlatTable.ofSteps [DecidableEq E] [Fintype E] [DecidableEq A] [Fintype A]
    (states : List S) (start : S × List A) (enabled : S → E → Bool)
    (step : S → E → S × List A) (stateName : S → String) (eventName : E → String)
    (actionName : A → String) : FlatTable := Id.run do
  let events := (Fintype.elems (α := E)).eraseDups
  let rows := states.flatMap fun s => events.filterMap fun e => Id.run do
    unless enabled s e do return none
    let (next, emitted) := step s e
    return some ⟨stateName s, eventName e, stateName next, emitted.map actionName⟩
  return ⟨states.map stateName, events.map eventName, (Fintype.elems (α := A)).eraseDups.map actionName,
    stateName start.1, start.2.map actionName, rows⟩

def Statechart.table [DecidableEq L] [Fintype L] [DecidableEq N] [Fintype N]
    [DecidableEq E] [Fintype E] [DecidableEq A] [Fintype A] (c : Statechart L N E A k) (_ : c.WellFormed)
    (stateName : Statechart.Config L N k → String) (eventName : E → String)
    (actionName : A → String) : FlatTable :=
  FlatTable.ofSteps c.flatten.reachableStates.val.eraseDups c.start
    (fun s e => (c.selectHandler s.1 e).isSome) c.step stateName eventName actionName

/-- Name active nodes from the same reachable configurations as the flat table.
Shallow-history slots affect the configuration ID, but membership uses only its active leaf. -/
def Statechart.nodePaths [DecidableEq L] [Fintype L] [DecidableEq N] [Fintype N]
    [DecidableEq E] [Fintype E] (c : Statechart L N E A k)
    (stateName : Statechart.Config L N k → String) (nodeName : N → String) : DSL.NodePaths :=
  ⟨(Fintype.elems (α := N)).eraseDups.map nodeName,
   c.flatten.reachableStates.val.eraseDups.map fun s => (stateName s, (c.path s.1).map nodeName)⟩

open Lean Elab Command

private def safeName (s : String) : Bool :=
  !s.isEmpty && s.toList.all (fun ch => ch.isAlphanum || ch == '_')

/-- Generate a concrete, nonrecursive extraction root for a finite table. The command
evaluates model data during elaboration. Its output consists of ordinary Lean definitions. -/
syntax (name := specializeFsm) "specialize_fsm " ident " from " term (" with_nodes " term)? : command

@[command_elab specializeFsm] unsafe def elabSpecialize : CommandElab := fun stx => do
  let `(specialize_fsm $id from $spec $[with_nodes $paths]?) := stx | throwUnsupportedSyntax
  let .str .anonymous name := id.getId | throwErrorAt id "expected a single machine name"
  let t ← liftTermElabM <| Term.evalTerm FlatTable (mkConst ``FlatTable) spec
  let hierarchy ← paths.mapM fun p => liftTermElabM <| Term.evalTerm DSL.NodePaths (mkConst ``DSL.NodePaths) p
  let identifiers := [name, t.initial] ++ t.states ++ t.events ++ t.actions ++ t.startup ++
    t.rows.flatMap (fun r => [r.source, r.event, r.target] ++ r.actions)
  unless identifiers.all safeName do throwErrorAt spec "expected bare identifiers in the flat table"
  let list := String.intercalate ", "
  let rows := t.rows.map fun r => s!"{r.source} on {r.event} => {r.target} emits [{list r.actions}]"
  let declaration := s!"fsm {name} where states [{list t.states}] events [{list t.events}] actions [{list t.actions}] initial {t.initial} transitions " ++ "{" ++ list rows ++ "} default stay"
  let startup := t.startup.foldr (fun a tail => s!"(.cons .{a} {tail})") ".nil"
  let parse (command : String) : CommandElabM Syntax := do
    match Parser.runParserCategory (← getEnv) `command command with
    | .ok syntaxTree => return syntaxTree
    | .error msg => throwErrorAt spec "invalid flat table: {msg}"
  DSL.declareFsm (← parse declaration) hierarchy
  elabCommand (← parse s!"def {name}.startResult : {name}.Result := ⟨{name}.initialState, {startup}⟩")

end LeanGoFsm

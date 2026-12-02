import Lean
import LeanGoFsm.Core

open Lean Elab Command

namespace LeanGoFsm.DSL

declare_syntax_cat fsmRow
syntax ident &"on" ident " => " ident &"emits" "[" ident,* "]" : fsmRow
syntax (name := fsmDecl) "fsm " ident " where"
  &"states" "[" ident,+ "]"
  &"events" "[" ident,+ "]"
  &"actions" "[" ident,+ "]"
  &"initial" ident
  &"transitions" "{" fsmRow,* "}" (" default " &"stay")? : command

/-- Restrict names to bare identifiers before embedding them in generated declarations. -/
private def bare (id : TSyntax `ident) : CommandElabM String := do
  let .str .anonymous name := id.getId | throwErrorAt id "expected a single identifier"
  unless name.toList.all (fun c => c.isAlphanum || c == '_') do
    throwErrorAt id "expected an alphanumeric identifier"
  return name

private def names (ids : Array (TSyntax `ident)) : CommandElabM (List String) := do
  let result := (← ids.mapM bare).toList
  unless result.Nodup do throwError "duplicate FSM constructor"
  return result

private def emit (source : String) : CommandElabM Unit := do
  match Parser.runParserCategory (← getEnv) `command source with
  | .ok stx => elabCommand stx
  | .error e => throwError "invalid generated FSM declaration: {e}"

private def enumDecl (kind : String) (values : List String) : CommandElabM Unit := do
  emit s!"inductive {kind} where\n  | {String.intercalate "\n  | " values}\n  deriving DecidableEq, Repr"
  let all := String.intercalate ", " (values.map ("." ++ ·))
  emit s!"instance : LeanGoFsm.Fintype {kind} where\n  elems := [{all}]\n  complete := by intro x; cases x <;> decide"

/-- Named active paths for a specialized configuration table. -/
structure NodePaths where
  nodes : List String
  paths : List (String × List String)
  deriving Inhabited

private def emitMembership (states : List String) (hierarchy : Option NodePaths) : CommandElabM Unit := do
  let layout := hierarchy.getD ⟨states, states.map fun s => (s, [s])⟩
  unless layout.nodes.Nodup && !layout.nodes.isEmpty &&
      layout.nodes.all (fun s => !s.isEmpty && s.toList.all (fun c => c.isAlphanum || c == '_')) do
    throwError "expected unique, bare node names"
  let sources := layout.paths.map Prod.fst
  unless sources.Nodup && sources.length == states.length && states.all sources.contains do
    throwError "expected an active path for each state"
  enumDecl "Node" layout.nodes
  let mut branches := #[]
  for (s, path) in layout.paths do
    unless !path.isEmpty && path.Nodup && path.all layout.nodes.contains do
      throwError "invalid active node path for {s}"
    let flags := layout.nodes.map fun n => s!"    | .{n} => {path.contains n}"
    branches := branches.push s!"  | .{s} => match node with\n{String.intercalate "\n" flags}"
  emit s!"def inState (state : State) (node : Node) : Bool :=\n  match state with\n{String.intercalate "\n" branches.toList}"

def declareFsm (stx : Syntax) (hierarchy : Option NodePaths := none) : CommandElabM Unit := do
  let `(fsm $name where states [$ss,*] events [$ee,*] actions [$aa,*] initial $init
      transitions { $rows,* } $[default%$fallback stay]?) := stx
    | throwUnsupportedSyntax
  let machineName ← bare name
  let states ← names ss.getElems
  let events ← names ee.getElems
  let actions ← names aa.getElems
  let initial ← bare init
  unless initial ∈ states do throwErrorAt init "unknown initial state"
  let mut table : Std.HashMap (String × String) (String × List String) := ∅
  for row in rows.getElems do
    let `(fsmRow| $s:ident on $e:ident => $t:ident emits [$as,*]) := row | throwUnsupportedSyntax
    let src ← bare s
    let event ← bare e
    let dest ← bare t
    unless src ∈ states do throwErrorAt s "unknown state"
    unless event ∈ events do throwErrorAt e "unknown event"
    unless dest ∈ states do throwErrorAt t "unknown destination"
    let outputs ← as.getElems.mapM fun a => do
      let action ← bare a
      unless action ∈ actions do throwErrorAt a "unknown action"
      return action
    if table.contains (src, event) then throwErrorAt row "duplicate transition for {src} on {event}"
    table := table.insert (src, event) (dest, outputs.toList)
  let mut branches := #[]
  let mut enabled := #[]
  let mut eventLists := #[]
  for state in states do
    let mut cases := #[]
    let mut flags := #[]
    for event in events do
      flags := flags.push s!"    | .{event} => {table.contains (state, event)}"
      let some (dest, outputs) := table.get? (state, event) <|> (fallback.map fun _ => (state, []))
        | throwErrorAt name "missing transition for {state} on {event}"
      let list := outputs.foldr (fun a tail => s!"(.cons .{a} {tail})") ".nil"
      cases := cases.push s!"    | .{event} => ⟨.{dest}, {list}⟩"
    let handled := events.filter fun e => table.contains (state, e)
    let list := handled.foldr (fun e rest => s!"(.cons .{e} {rest})") ".nil"
    eventLists := eventLists.push s!"  | .{state} => {list}"
    enabled := enabled.push s!"  | .{state} => match event with\n{String.intercalate "\n" flags.toList}"
    branches := branches.push s!"  | .{state} => match event with\n{String.intercalate "\n" cases.toList}"
  emit s!"namespace {machineName}"
  enumDecl "State" states
  enumDecl "Event" events
  enumDecl "Action" actions
  emitMembership states hierarchy
  emit "inductive Actions where | nil | cons : Action → Actions → Actions"
  emit "def Actions.toList : Actions → List Action | .nil => [] | .cons a rest => a :: rest.toList"
  emit "inductive Events where | nil | cons : Event → Events → Events"
  emit "def Events.toList : Events → List Event | .nil => [] | .cons e rest => e :: rest.toList"
  emit s!"def enabledEvents : State → Events\n{String.intercalate "\n" eventLists.toList}"
  emit "structure Result where\n  state : State\n  actions : Actions"
  emit s!"def stepResult (state : State) (event : Event) : Result :=\n  match state with\n{String.intercalate "\n" branches.toList}"
  emit "def step (state : State) (event : Event) : State × List Action :=\n  let r := stepResult state event\n  (r.state, r.actions.toList)"
  emit s!"def initialState : State := .{initial}"
  emit s!"def enabled (state : State) (event : Event) : Bool :=\n  match state with\n{String.intercalate "\n" enabled.toList}"
  emit "theorem enabledEvents_agreement (s : State) : (enabledEvents s).toList = (LeanGoFsm.Fintype.elems (α := Event)).filter (enabled s) := by cases s <;> rfl"
  emit "def machine : LeanGoFsm.Machine State Event Action := ⟨initialState, step⟩"
  emit s!"end {machineName}"

@[command_elab fsmDecl] def elabFsm : CommandElab := fun stx => declareFsm stx

end LeanGoFsm.DSL

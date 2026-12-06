import LeanGoFsm.Regions
import LeanGoFsm.Specialize

namespace LeanGoFsm.Regions

inductive Decision (T N : Type) where
  | selected (handler : T)
  | conflict (handler winner : T) (sharedExit : N)
  deriving DecidableEq, Repr, Inhabited

def Decision.winner? : Decision T N → Option T
  | .selected t => some t
  | .conflict .. => none

def Decision.handler : Decision T N → T
  | .selected t | .conflict t .. => t

def Decision.map (handler : T → U) (node : N → M) : Decision T N → Decision U M
  | .selected t => .selected (handler t)
  | .conflict t w n => .conflict (handler t) (handler w) (node n)

variable [DecidableEq N] (exits : T → List N)

private def blocker (prior : List T) (t : T) : Option (T × N) :=
  prior.findSome? fun w => ((exits t).find? (exits w).contains).map (w, ·)

/-- Consider only offered handlers, visiting them in declared priority order.
A conflict cites the most recent winning handler with a common exit. -/
private def scan (offered : T → Bool) (prior : List T) : List T → List (Decision T N)
  | [] => []
  | t :: ts =>
    if offered t then
      match blocker exits prior t with
      | some (w, n) => .conflict t w n :: scan offered prior ts
      | none => .selected t :: scan offered (t :: prior) ts
    else scan offered prior ts

def explain [DecidableEq T] (priority candidates : List T) : List (Decision T N) :=
  scan exits candidates.contains [] priority

private theorem scan_handlers (offered : T → Bool) (priority prior : List T) :
    (scan exits offered prior priority).map Decision.handler = priority.filter offered := by
  induction priority generalizing prior with
  | nil => rfl
  | cons t ts ih =>
    cases en : offered t with
    | false => simp [scan, en, ih]
    | true =>
      cases h : blocker exits prior t with
      | none => simp [scan, en, h, Decision.handler, ih]
      | some pair => obtain ⟨w, n⟩ := pair; simp [scan, en, h, Decision.handler, ih]

theorem explain_handlers [DecidableEq T] (priority candidates : List T) :
    (explain exits priority candidates).map Decision.handler = priority.filter candidates.contains :=
  scan_handlers ..

private theorem allowed_cons (w t : T) (prior : List T) :
    (blocker exits (w :: prior) t).isNone =
      ((blocker exits prior t).isNone && (exits t).all (fun n => !(exits w).contains n)) := by
  cases h : (exits t).find? (exits w).contains with
  | none =>
    have ha : (exits t).all (fun n => !(exits w).contains n) = true := by
      simpa using List.find?_eq_none.mp h
    rw [ha]
    simp only [blocker, List.findSome?_cons, h, Option.map_none, Bool.and_true]
  | some n =>
    have hn := List.mem_of_find?_eq_some h
    have hit := List.find?_some h
    have ha : (exits t).all (fun n => !(exits w).contains n) = false := by
      simp only [List.all_eq_false]
      exact ⟨n, hn, by simpa using hit⟩
    rw [ha]
    simp only [blocker, List.findSome?_cons, h, Option.map_some, Option.isNone_some, Bool.and_false]

private theorem scan_winners (offered : T → Bool) (priority prior : List T) :
    (scan exits offered prior priority).filterMap Decision.winner? =
      select exits priority (fun t => offered t && (blocker exits prior t).isNone) := by
  induction priority generalizing prior with
  | nil => rfl
  | cons t ts ih =>
    cases en : offered t with
    | false => simp [scan, select, en, ih]
    | true =>
      cases h : blocker exits prior t with
      | some pair => obtain ⟨w,n⟩ := pair; simp [scan, select, en, h, List.filterMap_cons, Decision.winner?, ih]
      | none => simp [scan, select, en, h, Decision.winner?, ih, allowed_cons, Bool.and_assoc]

theorem explain_winners [DecidableEq T] (priority candidates : List T) :
    (explain exits priority candidates).filterMap Decision.winner? = resolve exits priority candidates := by
  simpa only [explain, resolve, blocker, List.findSome?_nil, Option.isNone_none, Bool.and_true] using scan_winners exits candidates.contains priority []

/-- Each loss names a selected handler earlier in the report and a node in both exit sets. -/
def Witnessed (exits : T → List N) (prior : List T) : List (Decision T N) → Prop
  | [] => True
  | .selected t :: rest => Witnessed exits (t :: prior) rest
  | .conflict t w n :: rest => w ∈ prior ∧ n ∈ exits w ∧ n ∈ exits t ∧ Witnessed exits prior rest

omit [DecidableEq N] in
theorem Witnessed.map {exits : T → List N} {reported : U → List M}
    (handler : T → U) (node : N → M)
    (preserves : ∀ t n, n ∈ exits t → node n ∈ reported (handler t))
    (prior : List T) (ds : List (Decision T N)) (h : Witnessed exits prior ds) :
    Witnessed reported (prior.map handler) (ds.map (Decision.map handler node)) := by
  induction ds generalizing prior with
  | nil => trivial
  | cons d ds ih =>
    cases d with
    | selected t => exact ih (t :: prior) h
    | conflict t w n =>
      exact ⟨List.mem_map_of_mem h.1, preserves _ _ h.2.1, preserves _ _ h.2.2.1, ih prior h.2.2.2⟩

private theorem scan_witnessed (offered : T → Bool) (priority prior : List T) :
    Witnessed exits prior (scan exits offered prior priority) := by
  induction priority generalizing prior with
  | nil => trivial
  | cons t ts ih =>
    cases en : offered t with
    | false => simpa [scan, en] using ih prior
    | true =>
      cases h : blocker exits prior t with
      | none => simpa [scan, en, h, Witnessed] using ih (t :: prior)
      | some pair =>
        obtain ⟨w, n⟩ := pair
        obtain ⟨x, mem, eq⟩ := List.exists_of_findSome?_eq_some h
        obtain ⟨y, found, same⟩ := Option.map_eq_some_iff.mp eq
        cases same
        simp only [scan, en, ite_true, h, Witnessed]
        exact ⟨mem, List.contains_iff_mem.mp (List.find?_some found), List.mem_of_find?_eq_some found, ih prior⟩

theorem explain_witnessed [DecidableEq T] (priority candidates : List T) :
    Witnessed exits [] (explain exits priority candidates) := scan_witnessed ..

end LeanGoFsm.Regions

namespace LeanGoFsm.Explanation

inductive Phase where | Exit | Transition | Entry | Predicate
  deriving DecidableEq, Repr, Inhabited

/-- One state/event pair, with decisions in priority order and emissions in execution order. -/
structure Row where
  state : String
  event : String
  target : String
  decisions : List (Regions.Decision String String)
  emissions : List (String × Phase)
  deriving Inhabited

private def decisionTerm : Regions.Decision String String → String → String
  | .selected t, rest => s!"(.selected .{t} {rest})"
  | .conflict t w n, rest => s!"(.conflict .{t} .{w} .{n} {rest})"

private def phaseName : Phase → String
  | .Exit => "Exit" | .Transition => "Transition" | .Entry => "Entry" | .Predicate => "Predicate"

open Lean Elab Command

/-- Specialize an exhaustive diagnostic table against an existing FSM's state,
event, action and node types. Lean checks coverage of the generated matches. -/
syntax (name := specializeExplanations) "specialize_explanations " ident &"handlers" "[" ident,+ "]" " from " term : command

@[command_elab specializeExplanations] unsafe def elabExplain : CommandElab := fun stx => do
  let `(specialize_explanations $id handlers [$hs,*] from $spec) := stx | throwUnsupportedSyntax
  let ns ← DSL.bare id
  let handlers := (← hs.getElems.mapM DSL.bare).toList
  let rows ← liftTermElabM <| Term.evalTerm (List Row) (mkApp (mkConst ``List [.zero]) (mkConst ``Row)) spec
  let names := rows.flatMap fun r => [r.state, r.event, r.target] ++ r.emissions.map Prod.fst ++
    r.decisions.flatMap fun | .selected t => [t] | .conflict t w n => [t, w, n]
  unless names.all (fun n => !n.isEmpty && n.toList.all (fun c => c.isAlphanum || c == '_')) do
    throwErrorAt spec "expected bare identifiers in explanation rows"
  unless (rows.map fun r => (r.state, r.event)).Nodup do throwErrorAt spec "duplicate explanation for state and event"
  DSL.emit s!"namespace {ns}"
  DSL.enumDecl "Handler" handlers
  DSL.enumDecl "Phase" (List.map phaseName [.Exit, .Transition, .Entry, .Predicate])
  DSL.emit "inductive Decisions where\n  | nil\n  | selected (handler : Handler) (tail : Decisions)\n  | conflict (handler winner : Handler) (sharedExit : Node) (tail : Decisions)"
  DSL.emit "inductive Emissions where\n  | nil\n  | cons (action : Action) (phase : Phase) (tail : Emissions)"
  DSL.emit "structure Explained where\n  state : State\n  decisions : Decisions\n  emissions : Emissions"
  DSL.emit "def Decisions.toList : Decisions → List (LeanGoFsm.Regions.Decision Handler Node)\n  | .nil => []\n  | .selected t ds => .selected t :: ds.toList\n  | .conflict t w n ds => .conflict t w n :: ds.toList"
  DSL.emit "def Emissions.toList : Emissions → List (Action × Phase)\n  | .nil => []\n  | .cons a p rest => (a,p) :: rest.toList"
  let branches := (rows.map (·.state)).eraseDups.map fun state =>
    let events := (rows.filter (·.state == state)).map fun r =>
      let ds := r.decisions.foldr decisionTerm ".nil"
      let acts := r.emissions.foldr (fun (a, p) tail => s!"(.cons .{a} .{phaseName p} {tail})") ".nil"
      s!"    | .{r.event} => ⟨.{r.target}, {ds}, {acts}⟩"
    s!"  | .{state} => match event with\n{String.intercalate "\n" events}"
  DSL.emit s!"def explainResult (state : State) (event : Event) : Explained :=\n  match state with\n{String.intercalate "\n" branches}"
  DSL.emit "theorem explainResult_erases (s : State) (e : Event) :
  ((explainResult s e).state, (explainResult s e).emissions.toList.map Prod.fst) = step s e := by
  cases s <;> cases e <;> rfl"
  DSL.emit s!"end {ns}"

end LeanGoFsm.Explanation

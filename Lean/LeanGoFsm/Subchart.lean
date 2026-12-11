import LeanGoFsm.Product
import LeanGoFsm.Specialize

namespace LeanGoFsm

/-- Entry ports select live leaves. Reaching an exit leaf returns to the caller
in the same dispatch, after the child has emitted its own transition actions. -/
structure Subchart (L N E A Entry Exit : Type) (k : Nat) where
  chart : Statechart L N E A k
  entryLeaf : Entry → L
  exitPort : L → Option Exit
  liveEntry : ∀ p, exitPort (entryLeaf p) = none

namespace Subchart

/-- Synchronous call sites in a parent. Each owner surrounds the entire activation, including retries.
A total function binds each named outcome to one parent destination and its actions. -/
structure Caller (P Site E A Entry Exit : Type) where
  initial : P
  enter : P → List A
  leave : P → List A
  ownerEntry : Site → List A
  ownerExit : Site → List A
  handle : P → E → Option ((P ⊕ (Site × Entry)) × List A)
  continuation : Site → Exit → P × List A
  /-- An exact ancestor handler considered after child exact rules and before child wildcards. -/
  ownerFallback : Site → E → Option (P × List A) := fun _ _ => none

abbrev Location (P Site L N : Type) (k : Nat) := P ⊕ (Site × Statechart.Config L N k)

variable (child : Subchart L N E A Entry Exit k) (parent : Caller P Site E A Entry Exit)

private def call (site : Site) (p : Entry) : Location P Site L N k × List A :=
  let leaf := child.entryLeaf p
  (.inr (site, leaf, History.empty k), parent.ownerEntry site ++ (child.chart.path leaf).flatMap child.chart.entry)

private def leaveChild (site : Site) (leaf : L) (route : P × List A) : Location P Site L N k × List A :=
  (.inl route.1, (child.chart.path leaf).reverse.flatMap child.chart.exitActions ++
    (parent.ownerExit site ++ route.2 ++ parent.enter route.1))

/-- Named handlers on the child's path and then its owner precede every child wildcard. -/
def activeRule (site : Site) (leaf : L) (e : E) : Option ((N × Transition N A) ⊕ (P × List A)) :=
  match child.chart.nearestRule leaf e child.chart.handle with
  | some row => some (.inl row)
  | none => match parent.ownerFallback site e with
    | some route => some (.inr route)
    | none => (child.chart.wildcard.bind (child.chart.nearestRule leaf e)).map Sum.inl

private theorem active_child {site leaf e row}
    (selected : child.activeRule parent site leaf e = some (.inl row)) :
    child.chart.selectHandler leaf e = some row := by
  unfold activeRule at selected
  cases exactRule : child.chart.nearestRule leaf e child.chart.handle with
  | some rule =>
    have same : rule = row := by simpa [exactRule] using selected
    simp [Statechart.selectHandler, exactRule, same]
  | none =>
    cases owner : parent.ownerFallback site e with
    | some route => simp [exactRule, owner] at selected
    | none =>
      cases fallback : child.chart.wildcard.bind (child.chart.nearestRule leaf e) <;>
        simp_all [Statechart.selectHandler]

variable [DecidableEq N]

/-- Interpret a dispatch by delegating to the active child and returning on an exit. -/
def dispatch : Location P Site L N k → E → Location P Site L N k × List A
  | .inl p, e =>
    match parent.handle p e with
    | none => (.inl p, [])
    | some (.inl q, a) => (.inl q, parent.leave p ++ a ++ parent.enter q)
    | some (.inr (site, port), a) =>
      let (s, enter) := child.call parent site port
      (s, parent.leave p ++ a ++ enter)
  | .inr (site, s), e =>
    match child.activeRule parent site s.1 e with
    | none => (.inr (site, s), [])
    | some (.inr route) => child.leaveChild parent site s.1 route
    | some (.inl _) =>
      let (t, a) := child.chart.step s e
      match child.exitPort t.1 with
      | none => (.inr (site, t), a)
      | some x =>
        let (q, leave) := child.leaveChild parent site t.1 (parent.continuation site x)
        (q, a ++ leave)

/-- A handled step landing on a named exit immediately returns to this site's
unique continuation. All remaining child exits precede release of the owner. -/
theorem dispatch_exit (site : Site) (s : Statechart.Config L N k) (e : E)
    (handled : child.activeRule parent site s.1 e = some (.inl row))
    (outcome : child.exitPort (child.chart.step s e).1.1 = some x) :
    ∃ route : P × List A, parent.continuation site x = route ∧
      child.dispatch parent (.inr (site, s)) e =
        (.inl route.1, (child.chart.step s e).2 ++
          (child.chart.path (child.chart.step s e).1.1).reverse.flatMap child.chart.exitActions ++
          (parent.ownerExit site ++ route.2 ++ parent.enter route.1)) ∧
      ∀ other, parent.continuation site x = other → other = route := by
  refine ⟨_, rfl, ?_, fun _ h => h.symm⟩
  simp [dispatch, handled, outcome, leaveChild, List.append_assoc]

/-- A named child rule takes precedence over every named owner route. -/
theorem child_precedence (site : Site) (s : Statechart.Config L N k) (e : E)
    (handled : (child.chart.nearestRule s.1 e child.chart.handle).isSome) (fallback : Site → E → Option (P × List A)) :
    child.dispatch {parent with ownerFallback := fallback} (.inr (site, s)) e =
      child.dispatch parent (.inr (site, s)) e := by
  obtain ⟨rule, selected⟩ := Option.isSome_iff_exists.mp handled
  simp [dispatch, activeRule, selected, leaveChild]

/-- A silent stay in a live child consumes the event and retains its history and owner. -/
theorem dispatch_silent_stay (site : Site) (s : Statechart.Config L N k) (e : E)
    (selected : child.activeRule parent site s.1 e = some (.inl (src, .stay []))) (live : child.exitPort s.1 = none) :
    child.dispatch parent (.inr (site, s)) e = (.inr (site, s), []) := by
  simp [dispatch, Statechart.step, selected, child.active_child parent selected, Statechart.applyRule, Statechart.applyRuleWithEntry, live]

/-- An owner transition unwinds the current child path, exits this owner once,
runs this site's route actions, and enters the parent destination. -/
theorem dispatch_owner_fallback (site : Site) (s : Statechart.Config L N k) (e : E)
    (miss : child.chart.nearestRule s.1 e child.chart.handle = none) (route : parent.ownerFallback site e = some (p, a)) :
    child.dispatch parent (.inr (site, s)) e = (.inl p,
      (child.chart.path s.1).reverse.flatMap child.chart.exitActions ++
        (parent.ownerExit site ++ a ++ parent.enter p)) := by
  simp [dispatch, activeRule, miss, route, leaveChild]

/-- Inline a call site by substituting concrete states and lifecycle actions into
its handled edges. The resulting rows carry no entry ports, exit ports or calls. -/
def inlineEdge : Location P Site L N k → E → Option (Location P Site L N k × List A)
  | .inl p, e => (parent.handle p e).map fun (dst, a) =>
    let (q, enter) := match dst with
      | .inl q => (.inl q, parent.enter q)
      | .inr (site, port) => child.call parent site port
    (q, parent.leave p ++ a ++ enter)
  | .inr (site, s), e =>
    match child.activeRule parent site s.1 e with
    | none => none
    | some (.inr route) => some (child.leaveChild parent site s.1 route)
    | some (.inl (src, rule)) =>
      let (t, a) := child.chart.applyRule s src rule
      some <| match child.exitPort t.1 with
        | none => (.inr (site, t), a)
        | some x =>
          let (q, leave) := child.leaveChild parent site t.1 (parent.continuation site x)
          (q, a ++ leave)

theorem inlineEdge_dispatch (s : Location P Site L N k) (e : E) :
    (child.inlineEdge parent s e).getD (s, []) = child.dispatch parent s e := by
  cases s with
  | inl p =>
    cases h : parent.handle p e with
    | none => simp [inlineEdge, dispatch, h]
    | some row => obtain ⟨dst, a⟩ := row; rcases dst with q | ⟨site, port⟩ <;> simp [inlineEdge, dispatch, h]
  | inr active =>
    obtain ⟨site, s⟩ := active
    cases h : child.activeRule parent site s.1 e with
    | none => simp [inlineEdge, dispatch, h]
    | some row =>
      rcases row with ⟨src, rule⟩ | route
      · simp [inlineEdge, dispatch, Statechart.step, h, child.active_child parent h]
      · simp [inlineEdge, dispatch, h]

variable [DecidableEq P] [Fintype P] [DecidableEq Site] [Fintype Site]
variable [DecidableEq L] [Fintype L] [Fintype N] [Fintype E]

def composed : Machine (Location P Site L N k) E A := ⟨.inl parent.initial, child.dispatch parent⟩

variable [DecidableEq E]

/-- Materialize all substituted edges into a flat lookup machine. -/
def inlined : Machine (Location P Site L N k) E A :=
  Machine.tabulate (.inl parent.initial) fun s e => (child.inlineEdge parent s e).getD (s, [])

theorem inlined_step (s : Location P Site L N k) (e : E) :
    (child.inlined parent).step s e = child.dispatch parent s e := by
  rw [inlined, Machine.tabulate_step]
  exact child.inlineEdge_dispatch parent s e

/-- From any configuration, including restored child history, inlining preserves
both the final state and every action in order for arbitrary input traces. -/
theorem inlined_runFrom (s : Location P Site L N k) (es : List E) :
    (child.inlined parent).runFrom s es = (child.composed parent).runFrom s es := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih => simp [Machine.runFrom, inlined_step, composed, ih]

def table [DecidableEq A] [Fintype A] (_ : child.chart.WellFormed)
    (stateName : Location P Site L N k → String)
    (eventName : E → String) (actionName : A → String) : FlatTable :=
  let flat := child.inlined parent
  FlatTable.ofSteps flat.reachableStates.val.eraseDups (flat.init, parent.enter parent.initial)
    (fun s e => (child.inlineEdge parent s e).isSome) flat.step stateName eventName actionName

end Subchart
end LeanGoFsm

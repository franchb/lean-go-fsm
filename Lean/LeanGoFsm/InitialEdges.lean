import LeanGoFsm.Specialize

namespace LeanGoFsm

/-- The nodes before a direct target and the default path from that target are the two
parts of the existing leaf path. Only the second part traverses initial transitions. -/
def Statechart.defaultPath [DecidableEq N] (c : Statechart L N E A k) (node : N) : List N :=
  (c.path (c.initialLeaf node)).dropWhile (· != node)

/-- Every edge must select the immediate next node on the chart's default path. This
also rules out a missing edge at a composite, a skipped child and a cycle. -/
structure InitialEdges [DecidableEq N] (c : Statechart L N E A k) where
  child : N → Option (N × List A)
  path_eq : ∀ n, c.defaultPath n = n :: (match child n with
    | none => []
    | some (next, _) => c.defaultPath next)
  initialTarget : N
  initial_eq : c.initialLeaf initialTarget = c.initial

namespace InitialEdges
variable {L N E A : Type} {k : Nat} [DecidableEq N] {c : Statechart L N E A k}

theorem decreases (d : InitialEdges c) {n next : N} {acts : List A}
    (edge : d.child n = some (next, acts)) : (c.defaultPath next).length < (c.defaultPath n).length := by
  rw [d.path_eq n, edge]
  simp

/-- A list of action groups indexed by the entered nodes. Grouping lets a transition drop
retained ancestors before joining the trace. Each default edge follows its owner's entry. -/
def descent (d : InitialEdges c) (n : N) : List (List A) :=
  match _h : d.child n with
  | none => [c.entry n]
  | some (next, acts) => (c.entry n ++ acts) :: d.descent next
termination_by (c.defaultPath n).length
decreasing_by exact d.decreases (by assumption)

def directPath (d : InitialEdges c) (target : N) : List (List A) :=
  ((c.path (c.initialLeaf target)).takeWhile (· != target)).map c.entry ++ d.descent target

def start (d : InitialEdges c) : Statechart.Config L N k × List A :=
  ((c.initial, History.empty k), (d.directPath d.initialTarget).flatten)

/-- A history destination uses the ordinary history-entry lifecycle. Only an ordinary
direct destination or fresh startup traverses the explicitly declared initial edges. -/
def enter (d : InitialEdges c) : Destination N → L → Nat → List A
  | .direct target, _, keep => ((d.directPath target).drop keep).flatten
  | .history _, leaf, keep => ((c.path leaf).drop keep).flatMap c.entry

def step (d : InitialEdges c) (s : Statechart.Config L N k) (e : E) :
    Statechart.Config L N k × List A :=
  match c.selectHandler s.1 e with
  | none => (s, [])
  | some (source, rule) => c.applyRuleWithEntry d.enter s source rule

def runFrom (d : InitialEdges c) (s : Statechart.Config L N k) :
    List E → Statechart.Config L N k × List A
  | [] => (s, [])
  | e :: es =>
    let (t, a) := d.step s e
    let (u, b) := d.runFrom t es
    (u, a ++ b)

theorem descent_empty (d : InitialEdges c) (empty : ∀ n next acts, d.child n = some (next, acts) → acts = [])
    (n : N) : d.descent n = (c.defaultPath n).map c.entry := by
  rw [descent, d.path_eq n]
  split
  next edge => simp [edge]
  next next acts edge => simp [edge, empty n next acts edge, descent_empty d empty next]
termination_by (c.defaultPath n).length
decreasing_by exact d.decreases (by assumption)

theorem directPath_empty (d : InitialEdges c) (empty : ∀ n next acts, d.child n = some (next, acts) → acts = [])
    (n : N) : d.directPath n = (c.path (c.initialLeaf n)).map c.entry := by
  simp [directPath, descent_empty d empty, Statechart.defaultPath, ← List.map_append]

theorem start_empty (d : InitialEdges c) (empty : ∀ n next acts, d.child n = some (next, acts) → acts = []) :
    d.start = c.start := by
  simp [start, Statechart.start, directPath_empty d empty, d.initial_eq, List.flatMap_def]

theorem step_empty (d : InitialEdges c) (empty : ∀ n next acts, d.child n = some (next, acts) → acts = [])
    (s : Statechart.Config L N k) (e : E) : d.step s e = c.step s e := by
  cases h : c.selectHandler s.1 e with
  | none => simp [step, Statechart.step, h]
  | some pair =>
    obtain ⟨source, rule⟩ := pair
    simp only [step, Statechart.step, h]
    cases rule with
    | stay acts => rfl
    | external target acts =>
      cases target with
      | history n => rfl
      | direct n =>
        simp [Statechart.applyRule, Statechart.applyRuleWithEntry, Statechart.moveWithEntry, enter,
          directPath_empty d empty, List.flatMap_def, List.map_drop]
    | internal n acts =>
      simp [Statechart.applyRule, Statechart.applyRuleWithEntry, Statechart.moveWithEntry, enter,
        directPath_empty d empty, List.flatMap_def, List.map_drop]

theorem runFrom_empty (d : InitialEdges c) (empty : ∀ n next acts, d.child n = some (next, acts) → acts = [])
    (s : Statechart.Config L N k) (es : List E) : d.runFrom s es = c.runFrom s es := by
  induction es generalizing s with
  | nil => rfl
  | cons _ _ ih => simp [runFrom, Statechart.runFrom, step_empty d empty, ih]

def table [DecidableEq L] [Fintype L] [Fintype N] [DecidableEq E] [Fintype E] [DecidableEq A] [Fintype A]
    (d : InitialEdges c) (_ : c.WellFormed) (stateName : Statechart.Config L N k → String)
    (eventName : E → String) (actionName : A → String) : FlatTable :=
  FlatTable.ofSteps c.flatten.reachableStates.val.eraseDups d.start
    (fun s e => (c.selectHandler s.1 e).isSome) d.step stateName eventName actionName

end InitialEdges
end LeanGoFsm

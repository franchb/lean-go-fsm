import LeanGoFsm.ProductTable

namespace LeanGoFsm

/-- One activation of a parallel parent. The region machine commits one whole
observation. The final predicate sees its full configuration. -/
structure ParallelCompletion (S E A : Type) [DecidableEq S] [Fintype S] [Fintype E] where
  regions : Machine S E A
  allFinal : S → Bool

namespace ParallelCompletion
variable [DecidableEq S] [Fintype S] [Fintype E] (c : ParallelCompletion S E A)

/-- `some s` holds the running regions, `none` is the completed parent.
Region effects precede the parent completion action, which carries the right tag. -/
def settle (s : S) (actions : List A) : Option S × List (A ⊕ Unit) :=
  if c.allFinal s then (none, actions.map Sum.inl ++ [.inr ()])
  else (some s, actions.map Sum.inl)

def start := c.settle c.regions.init []

theorem initially_final (h : c.allFinal c.regions.init = true) : c.start = (none, [.inr ()]) := by
  simp [start, settle, h]

def step : Option S → E → Option S × List (A ⊕ Unit)
  | none, _ => (none, [])
  | some s, e =>
    let (next, actions) := c.regions.step s e
    c.settle next actions

def machine : Machine (Option S) E (A ⊕ Unit) := ⟨c.start.1, c.step⟩

theorem completed_run (es : List E) : c.machine.runFrom none es = (none, []) := by
  induction es with
  | nil => rfl
  | cons e es ih => exact ih

/-- Every committed observation in the prefix leaves at least one region unfinished. -/
def unfinishedThrough (s : S) : List E → Prop
  | [] => True
  | e :: es => c.allFinal (c.regions.step s e).1 = false ∧
      unfinishedThrough (c.regions.step s e).1 es

theorem run_before_completion (s : S) (es : List E) (h : c.unfinishedThrough s es) :
    c.machine.runFrom (some s) es =
      (some (c.regions.runFrom s es).1, (c.regions.runFrom s es).2.map Sum.inl) := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    obtain ⟨pending, later⟩ := h
    change (let (t, a) := c.step (some s) e
            let (last, out) := c.machine.runFrom t es
            (last, a ++ out)) = _
    simp [step, settle, pending, ih _ later, Machine.runFrom, List.map_append]

/-- At the first all-final commit the parent emits exactly one completion after
the region actions. Any suffix of the activation leaves this trace unchanged. -/
theorem first_completion (s : S) (pre : List E) (e : E) (post : List E)
    (pending : c.unfinishedThrough s pre)
    (final : c.allFinal (c.regions.step (c.regions.runFrom s pre).1 e).1 = true) :
    c.machine.runFrom (some s) (pre ++ e :: post) =
      (none, ((c.regions.runFrom s pre).2 ++ (c.regions.step (c.regions.runFrom s pre).1 e).2).map Sum.inl
        ++ [.inr ()]) := by
  rw [Machine.runFrom_append, c.run_before_completion s pre pending]
  have ended := c.completed_run post
  simp only [machine] at ended
  simp [Machine.runFrom, machine, step, settle, final, ended, List.map_append, List.append_assoc]

/-- Apply both projections to the same saved pair before deciding completion.
In particular neither the old-left/new-right nor the new-left/old-right pair can fire it. -/
theorem sync_completed_iff [DecidableEq T] [Fintype T] [Fintype F] [Fintype I]
    (left : Machine S E A) (right : Machine T F B) (toLeft : I → E) (toRight : I → F)
    (leftFinal : S → Bool) (rightFinal : T → Bool) (s : S × T) (i : I) :
    let joined : ParallelCompletion (S × T) I (A ⊕ B) :=
      ⟨left.syncProduct right toLeft toRight, fun t => leftFinal t.1 && rightFinal t.2⟩
    (joined.step (some s) i).1 = none ↔
      leftFinal (left.step s.1 (toLeft i)).1 = true ∧ rightFinal (right.step s.2 (toRight i)).1 = true := by
  dsimp [step, settle, Machine.syncProduct]
  split <;> simp_all

def table [DecidableEq E] [DecidableEq A] [Fintype A] (h : Machine.Handlers c.regions)
    (stateName : Option S → String) (eventName : E → String) (actionName : A ⊕ Unit → String) : FlatTable :=
  FlatTable.ofSteps c.machine.reachableStates.val.eraseDups c.start
    (fun s e => s.elim false (fun t => h.enabled t e)) c.step stateName eventName actionName

end ParallelCompletion
end LeanGoFsm

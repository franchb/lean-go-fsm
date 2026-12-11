import LeanGoFsm.Specialize

namespace LeanGoFsm

/-- Only input events belong to the public Go alphabet. -/
inductive Trigger (E : Type) where
  | input (event : E)
  | done
  | always
  deriving DecidableEq, Repr

/-- A single-leaf chart with final children and unconditional transitions. -/
structure CompletionChart (L N E A : Type) (k : Nat) where
  chart : Statechart L N (Trigger E) A k
  isFinal : L → Bool

namespace CompletionChart
variable {L N E A : Type} {k : Nat}

/-- At most one completion is pending: it is consumed before any eventless rule.
The current path identifies the parent of the newly entered final leaf. -/
structure Internal (L N : Type) (k : Nat) where
  config : Statechart.Config L N k
  pending : Bool

variable [DecidableEq N] (c : CompletionChart L N E A k)

private def parent? (leaf : L) : Option N :=
  if c.isFinal leaf then (c.chart.path leaf).reverse[1]? else none

private def entered (s : Statechart.Config L N k) : Internal L N k :=
  ⟨s, (c.parent? s.1).isSome⟩

private def takeRule (s : Statechart.Config L N k) (rule : N × Transition N A) :
    Internal L N k × List A :=
  let (next, out) := c.chart.applyRule s rule.1 rule.2
  match rule.2 with
  | .stay _ => (⟨next, false⟩, out)
  | _ => (c.entered next, out)

/-- A pending completion is offered once to the immediate parent. Otherwise the
innermost active eventless handler wins. Each taken rule uses chart lifecycle order. -/
def micro (i : Internal L N k) : Option (Internal L N k × List A) :=
  if i.pending then
    let handler := (c.parent? i.config.1).bind fun p => (c.chart.handle p .done).map (p, ·)
    some (handler.map (c.takeRule i.config) |>.getD (⟨i.config, false⟩, []))
  else (c.chart.nearestRule i.config.1 .always c.chart.handle).map (c.takeRule i.config)

/-- The rank covers the leaf, history and any outstanding parent notification. -/
def Decreases (rank : Internal L N k → Nat) : Prop := ∀ i,
  (c.micro i).all (fun (next, _) => decide (rank next < rank i)) = true

/-- A finite sequence of selected internal steps ending at a stable boundary. -/
inductive Settles : Internal L N k → Internal L N k → List A → Prop where
  | stop (h : c.micro i = none) : Settles i i []
  | more (h : c.micro i = some (next, out)) (rest : Settles next last later) :
      Settles i last (out ++ later)

theorem Settles.stable {i last out} (h : c.Settles i last out) : c.micro last = none := by
  induction h with
  | stop h => exact h
  | more _ _ ih => exact ih

theorem Settles.unique {i last out last' out'} (h : c.Settles i last out)
    (h' : c.Settles i last' out') : last = last' ∧ out = out' := by
  induction h generalizing last' out' with
  | stop h =>
    cases h' with
    | stop => exact ⟨rfl, rfl⟩
    | more other _ => simp [h] at other
  | more h _ ih =>
    cases h' with
    | stop other => simp [other] at h
    | more other rest =>
      rw [h] at other
      cases other
      obtain ⟨rfl, rfl⟩ := ih rest
      exact ⟨rfl, rfl⟩

/-- The decreasing rank justifies recursion and the returned witness records every microstep. -/
def settle (rank : Internal L N k → Nat) (ok : c.Decreases rank) (i : Internal L N k) :
    { r : Internal L N k × List A // c.Settles i r.1 r.2 } :=
  match h : c.micro i with
  | none => ⟨(i, []), .stop h⟩
  | some (next, out) =>
    let rest := settle rank ok next
    ⟨(rest.val.1, out ++ rest.val.2), .more h rest.property⟩
termination_by rank i
decreasing_by simpa [h] using ok i

/-- Settle after startup or a single external dispatch; retain its action prefix. -/
def finish (rank : Internal L N k → Nat) (ok : c.Decreases rank) (first : Internal L N k × List A) :
    Statechart.Config L N k × List A :=
  let rest := (c.settle rank ok first.1).val
  (rest.1.config, first.2 ++ rest.2)

/-- The public boundary has no pending completion and no enabled microstep.
Its tail is the unique finite internal trace following the first action list. -/
theorem finish_spec (rank) (ok : c.Decreases rank) (first : Internal L N k × List A) :
    let result := c.finish rank ok first
    let boundary : Internal L N k := ⟨result.1, false⟩
    ∃ tail, c.Settles first.1 boundary tail ∧ c.micro boundary = none ∧
      result.2 = first.2 ++ tail ∧
      ∀ other actions, c.Settles first.1 other actions → boundary = other ∧ tail = actions := by
  let r := c.settle rank ok first.1
  have stable := r.property.stable c
  have clear : (⟨r.val.1.config, false⟩ : Internal L N k) = r.val.1 := by
    cases h : r.val.1.pending with
    | false => rw [← h]
    | true => simp [micro, h] at stable
  dsimp only [finish]
  rw [clear]
  exact ⟨r.val.2, r.property, stable, rfl, fun _ _ h => r.property.unique c h⟩

def start (rank) (ok : c.Decreases rank) : Statechart.Config L N k × List A :=
  c.finish rank ok (c.entered c.chart.start.1, c.chart.start.2)

/-- Apply an external or raised delivery before settling the chart. -/
def dispatchRule (s : Statechart.Config L N k) :
    Option (N × Transition N A) → Internal L N k × List A
  | none => (⟨s, false⟩, [])
  | some rule => c.takeRule s rule

def dispatch (s : Statechart.Config L N k) (e : E) : Internal L N k × List A :=
  c.dispatchRule s (c.chart.selectHandler s.1 (.input e))

def step (rank) (ok : c.Decreases rank) (s : Statechart.Config L N k) (e : E) :
    Statechart.Config L N k × List A :=
  c.finish rank ok (c.dispatch s e)

/-- Specialize only configurations reachable after settling startup and external inputs. -/
def table [DecidableEq L] [Fintype L] [Fintype N] [DecidableEq E] [Fintype E]
    [DecidableEq A] [Fintype A] (_ : c.chart.WellFormed) (rank) (ok : c.Decreases rank)
    (stateName : Statechart.Config L N k → String) (eventName : E → String)
    (actionName : A → String) : FlatTable :=
  let initial := c.start rank ok
  let m : Machine (Statechart.Config L N k) E A := ⟨initial.1, c.step rank ok⟩
  FlatTable.ofSteps m.reachableStates.val.eraseDups initial
    (fun s e => (c.chart.selectHandler s.1 (.input e)).isSome) m.step stateName eventName actionName

end CompletionChart
end LeanGoFsm

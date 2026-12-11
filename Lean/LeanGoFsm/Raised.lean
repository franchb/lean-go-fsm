import LeanGoFsm.Completion

namespace LeanGoFsm

/-- Instructions in lifecycle order. Only emitted effects cross the Go boundary. -/
inductive Instruction (I A : Type) where
  | emit (effect : A)
  | raise (event : I)
  deriving DecidableEq, Repr

namespace Instruction

def effects (ops : List (Instruction I A)) : List A :=
  ops.filterMap fun | .emit a => some a | .raise _ => none

def events (ops : List (Instruction I A)) : List I :=
  ops.filterMap fun | .raise i => some i | .emit _ => none

end Instruction

/-- External inputs (inl) and raised events (inr) have separate alphabets.
Each delivery settles completion and automatic transitions before the next FIFO pop. -/
structure RaisedChart (L N E I A : Type) (k : Nat) [DecidableEq N] where
  completion : CompletionChart L N (Sum E I) (Instruction I A) k
  completionRank : CompletionChart.Internal L N k → Nat
  completionDecreases : completion.Decreases completionRank

namespace RaisedChart
open Instruction
variable {L N E I A : Type} {k : Nat} [DecidableEq N] (c : RaisedChart L N E I A k)
local notation "Config" => Statechart.Config L N k
local notation "Ops" => List (Instruction I A)

/-- Wildcards are public input handlers. Internally raised deliveries use exact handlers only. -/
def dispatch (s : Config) (event : Sum E I) : CompletionChart.Internal L N k × Ops :=
  match event with
  | .inl e => c.completion.dispatch s (.inl e)
  | .inr i =>
    let chart := c.completion.chart
    c.completion.dispatchRule s (chart.nearestRule s.1 (.input (.inr i)) chart.handle)

/-- A burst includes the selected rule, all pending completions, and automatic rules.
Raises from any of these steps retain their emission order in the FIFO. -/
def burst (s : Config) (event : Sum E I) : Config × Ops :=
  c.completion.finish c.completionRank c.completionDecreases (c.dispatch s event)

def Stable (s : Config) : Prop := c.completion.micro ⟨s, false⟩ = none

private theorem finish_stable (first) :
    c.Stable (c.completion.finish c.completionRank c.completionDecreases first).1 := by
  obtain ⟨_, _, h, _⟩ := c.completion.finish_spec _ c.completionDecreases first
  exact h

/-- Independent reference for one delivery: apply the selected rule, then follow
the completion/eventless small-step relation to its stable boundary. -/
def Burst (s : Config) (event : Sum E I) (next : Config) (ops : Ops) : Prop :=
  let first := c.dispatch s event
  ∃ tail, c.completion.Settles first.1 ⟨next, false⟩ tail ∧ ops = first.2 ++ tail

theorem burst_iff (s : Config) (event : Sum E I) (next : Config) (ops : Ops) :
    c.burst s event = (next, ops) ↔ c.Burst s event next ops := by
  let first := c.dispatch s event
  let result := c.completion.finish c.completionRank c.completionDecreases first
  obtain ⟨tail, trace, _, output, unique⟩ :=
    c.completion.finish_spec c.completionRank c.completionDecreases first
  change result = (next, ops) ↔ _
  change c.completion.Settles first.1 ⟨result.1, false⟩ tail at trace
  change result.2 = first.2 ++ tail at output
  constructor
  · intro eq
    rw [eq] at trace output
    exact ⟨tail, trace, output⟩
  · rintro ⟨later, other, rfl⟩
    obtain ⟨same, rfl⟩ := unique _ _ other
    exact Prod.ext (congrArg CompletionChart.Internal.config same) output

/-- The rank covers the configuration and the entire unbounded queue. Unhandled
internal events also consume their head. -/
def Decreases (rank : Config → List I → Nat) : Prop := ∀ s e rest,
  let (next, ops) := c.burst s (.inr e)
  rank next (rest ++ events ops) < rank s (e :: rest)

/-- Reference execution. Each record keeps delivered events and newly raised events
in chronological order, including repeated occurrences of the same event. -/
inductive Drains : Config → List I → Config → List A → List I → List I → Prop where
  | empty : Drains s [] s [] [] []
  | pop (step : c.Burst s (.inr e) next ops)
      (tail : Drains next (rest ++ events ops) last out served raised) :
      Drains s (e :: rest) last (effects ops ++ out) (e :: served) (events ops ++ raised)

theorem Drains.fifo (h : c.Drains s queue last out served raised) :
    served = queue ++ raised := by
  induction h with
  | empty => rfl
  | pop _ _ ih => simp [ih, List.append_assoc]

theorem Drains.stable (h : c.Drains s queue last out served raised) (initial : c.Stable s) :
    c.Stable last := by
  induction h with
  | empty => exact initial
  | pop step _ ih =>
    obtain ⟨_, trace, _⟩ := step
    exact ih (trace.stable _)

theorem Drains.unique (h : c.Drains s queue last out served raised)
    (other : c.Drains s queue last' out' served' raised') : last = last' ∧ out = out' := by
  induction h generalizing last' out' served' raised' with
  | empty => cases other; exact ⟨rfl, rfl⟩
  | pop step _ ih =>
    cases other with
    | pop step' tail =>
      have eq := (c.burst_iff ..).2 step
      have step' := (c.burst_iff ..).2 step'
      rw [eq] at step'
      cases step'
      obtain ⟨rfl, rfl⟩ := ih tail
      exact ⟨rfl, rfl⟩

/-- Termination follows from the supplied rank. The witness records every pop. -/
def drain (rank) (ok : c.Decreases rank) (s : Config) (queue : List I) :
    {r : Config × List A // ∃ served raised, c.Drains s queue r.1 r.2 served raised} :=
  match queue with
  | [] => ⟨(s, []), [], [], .empty⟩
  | e :: rest =>
    match h : c.burst s (.inr e) with
    | (next, ops) =>
      let tail := drain rank ok next (rest ++ events ops)
      ⟨(tail.val.1, effects ops ++ tail.val.2), by
        obtain ⟨served, raised, spec⟩ := tail.property
        exact ⟨e :: served, events ops ++ raised, .pop ((c.burst_iff ..).1 h) spec⟩⟩
termination_by rank s queue
decreasing_by simpa only [h] using ok s e rest

def finish (rank) (ok : c.Decreases rank) (first : Config × Ops) : Config × List A :=
  let tail := (c.drain rank ok first.1 (events first.2)).val
  (tail.1, effects first.2 ++ tail.2)

/-- The public configuration and ordered effects are the unique reference outcome;
the completed delivery sequence is exactly the sequence enqueued. -/
def Outcome (first : Config × Ops) (result : Config × List A) : Prop :=
  c.Stable result.1 ∧
  (∃ out served raised, c.Drains first.1 (events first.2) result.1 out served raised ∧
    result.2 = effects first.2 ++ out ∧ served = events first.2 ++ raised) ∧
  ∀ last out served raised, c.Drains first.1 (events first.2) last out served raised →
    result = (last, effects first.2 ++ out)

theorem finish_spec (rank) (ok : c.Decreases rank) (first) (stable : c.Stable first.1) :
    c.Outcome first (c.finish rank ok first) := by
  obtain ⟨served, raised, h⟩ := (c.drain rank ok first.1 (events first.2)).property
  refine ⟨h.stable c stable, ⟨_, served, raised, h, rfl, h.fifo c⟩, ?_⟩
  intro last out _ _ other
  obtain ⟨eqState, eqOut⟩ := h.unique c other
  simp only [finish, eqState, eqOut]

def start (rank) (ok : c.Decreases rank) : Config × List A :=
  c.finish rank ok (c.completion.start c.completionRank c.completionDecreases)

def step (rank) (ok : c.Decreases rank) (s : Config) (e : E) : Config × List A :=
  c.finish rank ok (c.burst s (.inl e))

theorem start_spec (rank) (ok : c.Decreases rank) :
    c.Outcome (c.completion.start c.completionRank c.completionDecreases) (c.start rank ok) :=
  c.finish_spec rank ok _ (c.finish_stable _)

theorem step_spec (rank) (ok : c.Decreases rank) (s : Config) (e : E) :
    c.Outcome (c.burst s (.inl e)) (c.step rank ok s e) :=
  c.finish_spec rank ok _ (c.finish_stable _)

/-- Specialize stable boundaries and the public input/effect alphabets for Go. -/
def table [DecidableEq L] [Fintype L] [Fintype N] [DecidableEq E] [Fintype E]
    [DecidableEq A] [Fintype A] (_ : c.completion.chart.WellFormed) (rank) (ok : c.Decreases rank)
    (stateName : Config → String) (eventName : E → String) (actionName : A → String) : FlatTable :=
  let initial := c.start rank ok
  let m : Machine Config E A := ⟨initial.1, c.step rank ok⟩
  FlatTable.ofSteps m.reachableStates.val.eraseDups initial
    (fun s e => (c.completion.chart.selectHandler s.1 (.input (.inl e))).isSome)
    m.step stateName eventName actionName

end RaisedChart
end LeanGoFsm

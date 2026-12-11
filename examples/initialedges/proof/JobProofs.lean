import JobContract

namespace JobProofs
open LeanGoFsm JobContract

private theorem walk_exists [DecidableEq N] {c : Statechart L N E A k} (d : InitialEdges c) (n : N) :
    Walk d n (d.descent n) := by
  rw [InitialEdges.descent]
  split
  next h => exact .leaf h
  next next acts h => exact .edge h (walk_exists d next)
termination_by (c.defaultPath n).length
decreasing_by exact d.decreases (by assumption)

private theorem walk_unique [DecidableEq N] {c : Statechart L N E A k} (d : InitialEdges c)
    {n groups} (walk : Walk d n groups) : groups = d.descent n := by
  induction walk with
  | leaf h => rw [InitialEdges.descent]; split <;> simp_all
  | edge h below ih => rw [InitialEdges.descent]; split <;> simp_all

theorem entry_order : entryOrder := by
  intro L N E A inst k c d n
  refine ⟨d.descent n, walk_exists d n, fun _ h => walk_unique d h, fun _ => rfl, ?_⟩
  intro h
  cases h
  rfl

theorem empty_trace : emptyTrace := by
  intro L N E A inst k c d h
  exact ⟨d.start_empty h, d.runFrom_empty h⟩

private def groups : JobChart.Node → List (List JobChart.Effect)
  | .Idle => [[]]
  | .Job => [[.EnterJob, .Allocate], [.EnterInner, .Prepare], [.EnterReview]]
  | .Inner => [[.EnterInner, .Prepare], [.EnterReview]]
  | .Review => [[.EnterReview]]

private theorem groups_eq : JobChart.defaults.descent = groups := by
  funext n
  symm
  apply walk_unique
  have review : Walk JobChart.defaults .Review [[.EnterReview]] := .leaf rfl
  have inner : Walk JobChart.defaults .Inner [[.EnterInner, .Prepare], [.EnterReview]] :=
    .edge (next := JobChart.Node.Review) (actions := [JobChart.Effect.Prepare]) rfl review
  cases n with
  | Idle => exact .leaf rfl
  | Job => exact .edge (next := JobChart.Node.Inner) (actions := [JobChart.Effect.Allocate]) rfl inner
  | Inner => exact inner
  | Review => exact review

private theorem enter_eq : JobChart.defaults.enter = fun dest leaf keep => match dest with
    | .direct n => ((((JobChart.chart.path (JobChart.chart.initialLeaf n)).takeWhile (· != n)).map
        JobChart.chart.entry ++ groups n).drop keep).flatten
    | .history _ => ((JobChart.chart.path leaf).drop keep).flatMap JobChart.chart.entry := by
  funext dest leaf keep
  cases dest <;> simp [InitialEdges.enter, InitialEdges.directPath, groups_eq]

theorem specialized_trace : specializedTrace := by
  constructor
  · simp only [InitialEdges.start, InitialEdges.directPath, groups_eq]; decide
  · intro s es
    have one : ∀ s e, (config (Job.machine.step s e).1, (Job.machine.step s e).2.map effect) =
        JobChart.defaults.step (config s) (signal e) := by
      intro s e; simp only [InitialEdges.step, enter_eq]; cases s <;> cases e <;> decide
    induction es generalizing s with
    | nil => rfl
    | cons e es ih =>
      simp only [List.map_cons, InitialEdges.runFrom, ← one, Machine.runFrom, List.map_append]
      rw [← ih (Job.machine.step s e).1]

end JobProofs

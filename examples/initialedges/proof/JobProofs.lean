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

private theorem distinct_keys [DecidableEq K] (xs : List K) : xs.eraseDups.Nodup := by
  match xs with
  | [] => simp
  | x :: rest =>
    rw [List.eraseDups_cons, List.nodup_cons]
    exact ⟨by simp, distinct_keys _⟩
termination_by xs.length
decreasing_by exact Nat.lt_succ_of_le (List.length_filter_le ..)

/-- A matching row can only occur in its own group. The list of keys has at most one
copy of that group, even when the original finite enumeration contained duplicates. -/
private theorem filter_groups [DecidableEq K] (keys : List K) (unique : keys.Nodup) (key : K)
    (rows : K → List V) (matchRow : V → Bool)
    (belongs : ∀ k row, row ∈ rows k → matchRow row = true → k = key) :
    (keys.flatMap rows).filter matchRow = if key ∈ keys then (rows key).filter matchRow else [] := by
  induction keys with
  | nil => simp
  | cons k ks ih =>
    obtain ⟨absent, rest⟩ := List.nodup_cons.mp unique
    rw [List.flatMap_cons, List.filter_append, ih rest]
    by_cases eq : k = key
    · subst k; simp [absent]
    · have noRows : (rows k).filter matchRow = [] := List.filter_eq_nil_iff.mpr
          (fun r hr hm => eq (belongs k r hr hm))
      simp [noRows, Ne.symm eq]

private theorem option_rows (keys : List K) (f : K → Option V) :
    keys.filterMap f = keys.flatMap (fun k => (f k).toList) := by
  induction keys with
  | nil => rfl
  | cons k ks ih => cases h : f k <;> simp [h, ih]

private theorem matching_rows [DecidableEq S] [DecidableEq E] [Fintype E] [DecidableEq A] [Fintype A]
    (states : List S) (unique : states.Nodup)
    (start : S × List A) (enabled : S → E → Bool) (step : S → E → S × List A)
    (sn : S → String) (en : E → String) (an : A → String)
    (hs : Function.Injective sn) (he : Function.Injective en) (s : S) (reachable : s ∈ states) (e : E) :
    (FlatTable.ofSteps states start enabled step sn en an).rows.filter (rowKey (sn s) (en e)) =
      if enabled s e then [⟨sn s, en e, sn (step s e).1, (step s e).2.map an⟩] else [] := by
  let events := (Fintype.elems (α := E)).eraseDups
  let row (x : S) (y : E) : FlatRow := ⟨sn x, en y, sn (step x y).1, (step x y).2.map an⟩
  let emit (x : S) (y : E) : Option FlatRow := if enabled x y then some (row x y) else none
  have definition : (FlatTable.ofSteps states start enabled step sn en an).rows =
      states.flatMap (fun x => events.filterMap (emit x)) := by
    apply congrArg (List.flatMap · states)
    funext x
    apply congrArg (List.filterMap · events)
    funext y
    cases h : enabled x y <;> simp [emit, row, h, pure, Id.run]
  rw [definition, filter_groups states unique s, ite_eq_left reachable, option_rows]
  · rw [filter_groups events (distinct_keys _) e, ite_eq_left (List.mem_eraseDups.mpr (Fintype.complete e))]
    · cases h : enabled s e <;> simp [emit, h, row, rowKey]
    · intro y r member matched
      cases h : enabled s y <;> simp [emit, h] at member
      subst r
      exact he (by simpa [row, rowKey] using matched)
  · intro x r member matched
    obtain ⟨y, _, equal⟩ := List.mem_filterMap.mp member
    cases h : enabled x y <;> simp [emit, h] at equal
    subst r
    exact hs (by simpa [row, rowKey] using (Bool.and_eq_true_iff.mp matched).1)

private theorem step_config [DecidableEq N] {c : Statechart L N E A k} (d : InitialEdges c)
    (s : Statechart.Config L N k) (e : E) : (d.step s e).1 = (c.step s e).1 := by
  cases h : c.selectHandler s.1 e with
  | none => simp [InitialEdges.step, Statechart.step, h]
  | some pair =>
    obtain ⟨source, rule⟩ := pair
    cases rule <;> simp [InitialEdges.step, Statechart.step, h, Statechart.applyRule,
      Statechart.applyRuleWithEntry, Statechart.moveWithEntry]

theorem table_agreement : tableAgreement := by
  intro L N E A dl fl dn fn de fe da fa k c d wf sn en an hs he
  refine ⟨rfl, rfl, ?_⟩
  let t := d.table wf sn en an
  have rows (s) (hr : c.flatten.Reachable s) (e) := matching_rows
    c.flatten.reachableStates.val.eraseDups (distinct_keys _) d.start
    (fun s e => (c.selectHandler s.1 e).isSome) d.step sn en an hs he s
    (List.mem_eraseDups.mpr ((c.flatten.reachableStates.property s).mpr hr)) e
  intro s hr
  refine ⟨rows s hr, ?_⟩
  intro es
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    have next : c.flatten.Reachable (d.step s e).1 := by
      rw [step_config, ← c.flatten_step]
      exact .next hr e
    have findRow := congrArg List.head? (rows s hr e)
    change ((t.rows.filter (rowKey (sn s) (en e))).head?) = _ at findRow
    rw [List.head?_filter] at findRow
    dsimp only [t] at findRow
    cases selected : c.selectHandler s.1 e with
    | none =>
      have stay : d.step s e = (s, []) := by simp [InitialEdges.step, selected]
      simp only [selected, Option.isSome_none, Bool.false_eq_true, ite_false, List.head?_nil] at findRow
      simp [runRows, InitialEdges.runFrom, stay, findRow, ih s hr]
    | some rule =>
      simp only [selected, Option.isSome_some, ite_true, List.head?_cons] at findRow
      simp only [List.map_cons, runRows, findRow, InitialEdges.runFrom, List.map_append]
      rw [ih _ next]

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

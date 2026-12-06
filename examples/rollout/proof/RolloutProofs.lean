import RolloutContract

namespace RolloutProofs
open LeanGoFsm Rollout RolloutModel RolloutRegions RolloutContract

theorem initial_pair : initialAgreement := rfl

private theorem product_step (p : Pair) (e : Signal) :
    machine.step (active p) (sample e) = (active (model.step p e).1, (model.step p e).2.map productAction) := by
  obtain ⟨c,t⟩ := p
  cases c <;> cases t <;> cases e with
  | containers b | target b => cases b <;> rfl
  | observed l r => cases l <;> cases r <;> rfl

theorem specialized_run_agrees : runAgreement := by
  intro p es
  induction es generalizing p with
  | nil => rfl
  | cons e es ih =>
    simp only [List.map_cons, Machine.runFrom, product_step, ih, List.map_append]

private theorem recover_components (out : List Effect) :
    (out.map productAction).filterMap component? = out.filterMap Sum.getLeft? := by
  rw [List.filterMap_map]
  congr 1
  funext a
  rcases a with ((a | a) | b) <;> first | cases a <;> rfl | cases b <;> rfl

private theorem recover_crossings (out : List Effect) :
    (out.map productAction).filterMap crossing? = out.filterMap Sum.getRight? := by
  rw [List.filterMap_map]
  congr 1
  funext a
  rcases a with ((a | a) | b) <;> first | cases a <;> rfl | cases b <;> rfl

theorem base_run_agrees : baseAgreement := by
  intro p es
  rw [specialized_run_agrees]
  have h := base.onChange_runFrom_base ready p es
  exact ⟨congrArg (active ∘ Prod.fst) h, (recover_components _).trans (congrArg Prod.snd h)⟩

theorem readiness_changes_exact : readinessChanges := by
  intro p es
  rw [specialized_run_agrees]
  exact (recover_crossings _).trans (base.onChange_runFrom_changes ready p es)

theorem step_actions_in_order : crossingOrder := by
  intro p e
  change (machine.step _ _).2 = _
  rw [product_step]
  simp [model, Machine.onChange, productAction]

private theorem skip_unobserved (s : Condition.State) (events : List Condition.Event) :
    Condition.machine.runFrom s events = Condition.machine.runFrom s (events.filter (· != .Unobserved)) := by
  induction events generalizing s with
  | nil => rfl
  | cons e es ih =>
    cases s <;> cases e <;> first
      | exact ih _
      | exact congrArg (fun (r : Condition.State × List Condition.Action) => (r.1, .Changed :: r.2)) (ih _)

private theorem containers_up (p : Pair) : inState (active p) .ContainersUp = (p.1 == .Up) := by
  obtain ⟨c,t⟩ := p; cases c <;> cases t <;> rfl

private theorem target_up (p : Pair) : inState (active p) .TargetUp = (p.2 == .Up) := by
  obtain ⟨c,t⟩ := p; cases c <;> cases t <;> rfl

theorem containers_run_independently : containerProjection := by
  intro p es
  have ⟨hs, ha⟩ := base_run_agrees p es
  have h := (Condition.machine.syncProduct_runFrom_left Condition.machine toContainers toTarget p es).trans
    (skip_unobserved _ _)
  dsimp only
  rw [hs, ha, containers_up]
  exact ⟨congrArg (fun r => r.1 == .Up) h, congrArg Prod.snd h⟩

theorem target_runs_independently : targetProjection := by
  intro p es
  have ⟨hs, ha⟩ := base_run_agrees p es
  have h := (Condition.machine.syncProduct_runFrom_right Condition.machine toContainers toTarget p es).trans
    (skip_unobserved _ _)
  dsimp only
  rw [hs, ha, target_up]
  exact ⟨congrArg (fun r => r.1 == .Up) h, congrArg Prod.snd h⟩

theorem whole_observation_step : wholeObservation := by
  rintro ⟨c,t⟩ l r
  cases c <;> cases t <;> cases l <;> cases r <;> rfl

theorem ready_iff_both : readiness := by intro s; cases s <;> rfl

theorem selected_exits_disjoint : disjointExits := by
  intro order p o
  exact Regions.selected_disjoint _ _ _

theorem next_configuration_legal : legalStep := by
  intro s e
  generalize (step s e).1 = t
  unfold legal
  cases t <;> decide

theorem traversal_independent : traversalAgreement := by
  intro order perm s o
  have same (p : Pair) : winners order p o = winners traversal p o :=
    Regions.resolve_perm _ _ (perm.flatMap_right (offers p o))
  cases s with
  | none => cases o with
    | review b => cases b <;> rfl
    | sample e => cases e with
      | containers b | target b => cases b <;> rfl
      | observed l r => cases l <;> cases r <;> rfl
  | some p =>
    simp only [dispatch, same]
    obtain ⟨c,t⟩ := p
    cases c <;> cases t <;> cases o with
    | review b => cases b <;> rfl
    | sample e => cases e with
      | containers b | target b => cases b <;> rfl
      | observed l r => cases l <;> cases r <;> rfl

theorem abort_suppresses_promotion : abortWins := by
  rintro ⟨c,t⟩
  cases c <;> cases t <;> rfl

theorem review_enables_both : competingReview := ⟨rfl, rfl, rfl⟩

theorem explanation_erases : explanationErases := explainResult_erases

theorem explanation_agreement : explanationAgreement := by
  constructor
  · rintro ⟨c,t⟩ o
    cases c <;> cases t <;> cases o with
    | review b => cases b <;> exact ⟨rfl, rfl⟩
    | sample s => cases s with
      | containers b | target b => cases b <;> exact ⟨rfl, rfl⟩
      | observed l r => cases l <;> cases r <;> exact ⟨rfl, rfl⟩
  · intro e; cases e <;> exact ⟨rfl, rfl⟩

theorem conflicts_have_witnesses : conflictWitnesses := by
  intro p o
  rw [(explanation_agreement.1 p o).1]
  have witnessed := Regions.explain_witnessed (exits p) priority (traversal.flatMap (offers p o))
  exact Regions.Witnessed.map (exits := exits p) (reported := publicExits p) publicHandler publicNode
    (by intro t n hn; cases t <;> exact List.mem_map_of_mem hn) _ _ witnessed

end RolloutProofs

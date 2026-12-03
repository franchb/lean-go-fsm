import RolloutContract

namespace RolloutProofs
open LeanGoFsm Rollout RolloutModel RolloutContract

theorem initial_pair : initialAgreement := rfl

private theorem one_step (s : State) (e : Event) :
    (pair (step s e).1, (step s e).2.map owner) = model.step (pair s) (route e) := by
  cases s <;> cases e <;> rfl

theorem specialized_run_agrees : runAgreement := by
  intro s es
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simp only [List.map_cons, Machine.runFrom, ← one_step, List.map_append]
    rw [← ih (step s e).1]
    rfl

theorem base_run_agrees : baseAgreement := by
  intro s es
  have h := congrArg (fun (r : Pair × List Effect) => (r.1, r.2.filterMap Sum.getLeft?))
    (specialized_run_agrees s es)
  exact h.trans (base.onChange_runFrom_base ready (pair s) (es.map route))

theorem readiness_changes_exact : readinessChanges := by
  intro s es
  have h := congrArg (fun (r : Pair × List Effect) => r.2.filterMap Sum.getRight?)
    (specialized_run_agrees s es)
  exact h.trans (base.onChange_runFrom_changes ready (pair s) (es.map route))

theorem step_actions_in_order : crossingOrder := by
  intro s e
  cases s <;> cases e <;> rfl

theorem containers_run_independently : containerProjection := by
  intro s es
  have h := congrArg (fun (r : Pair × List ComponentEffect) => (r.1.1, r.2.filterMap Sum.getLeft?))
    (base_run_agrees s es)
  exact h.trans (Condition.machine.product_runFrom_left Condition.machine (pair s) (es.map route))

theorem target_runs_independently : targetProjection := by
  intro s es
  have h := congrArg (fun (r : Pair × List ComponentEffect) => (r.1.2, r.2.filterMap Sum.getRight?))
    (base_run_agrees s es)
  exact h.trans (Condition.machine.product_runFrom_right Condition.machine (pair s) (es.map route))

theorem ready_iff_both : readiness := by intro s; cases s <;> decide
end RolloutProofs

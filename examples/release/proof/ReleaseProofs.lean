import ReleaseContract

namespace ReleaseProofs
open LeanGoFsm Release ReleaseModel ReleaseContract

theorem startup_agreement : startup := ⟨rfl, rfl, rfl⟩

private theorem one_step (s : State) (e : Event) :
    (configuration (step s e).1, (step s e).2.map effect) =
      release.machine.step (configuration s) (observation e) := by
  cases s <;> cases e <;> rfl

theorem dispatch_agreement : traceAgreement := by
  intro s es
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simp only [Machine.runFrom, List.map_cons, ← one_step, List.map_append]
    rw [← ih (step s e).1]
    rfl

theorem enabled_agreement : enabledAgreement := by intro s e; cases s <;> cases e <;> rfl

theorem publish_after_both_updates : committedJoin := by intro s e; cases s <;> cases e <;> rfl

theorem publish_once : publishCount := by
  have stopped (es : List Event) : machine.runFrom .Published es = (.Published, []) := by
    induction es with
    | nil => rfl
    | cons e es ih => cases e <;> exact ih
  have one (s : State) (e : Event) : (machine.step s e).2.count .Publish =
      (if s = .Published then 0 else if (machine.step s e).1 = .Published then 1 else 0) := by
    cases s <;> cases e <;> decide
  intro s es
  induction es generalizing s with
  | nil => cases s <;> rfl
  | cons e es ih =>
    simp only [Machine.runFrom, List.count_append, one, ih]
    by_cases already : s = .Published
    · subst s; cases e <;> rfl
    · by_cases now : (machine.step s e).1 = .Published <;> simp [already, now, stopped] <;> split <;> simp_all

end ReleaseProofs

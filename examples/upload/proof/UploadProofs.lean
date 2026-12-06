import UploadContract

namespace UploadProofs
open Upload UploadContract

private theorem one_step (s : State) (e : Event) :
    (config (step s e).1, (step s e).2.map effect) = UploadChart.chart.step (config s) (signal e) := by
  cases s <;> cases e <;> rfl

theorem flat_trace_agreement : traceAgreement := by
  intro s es
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simp only [List.map_cons, LeanGoFsm.Statechart.runFrom, ← one_step,
      LeanGoFsm.Machine.runFrom, List.map_append]
    have later := ih (step s e).1
    rw [← later]
    rfl

theorem resume_saved_grandchild : deepResume := by
  intro s
  cases s <;> decide +kernel

theorem startup_agreement : startup := rfl

private theorem ignore (s : State) : (stepResult s .Ignore).state = s ∧
    (stepResult s .Ignore).actions.toList = [] ∧ enabled s .Ignore = false := by
  cases s <;> decide

theorem stale_timeout_ignored : staleTimeout := by
  intro s d t h
  simp [unchanged, stepInput, classify, update, Ne.symm h, (ignore s).1, (ignore s).2]

theorem wrong_ack_ignored : wrongAck := by
  intro s d p t h
  rcases h with h | h <;>
    simp [unchanged, stepInput, classify, update, Ne.symm h, (ignore s).1, (ignore s).2]

theorem resume_rearms_pending_part : resumeWaiting := by
  intro d t h
  simp [stepInput, classify, h, update, stepResult, Actions.toList, enabled]

theorem typed_step_refines_policy : typedRefinement := by intro s d i; rfl

theorem enabled_input_iff_handler_selected : inputHandlerAgreement := by
  have finiteAgreement (s : State) (e : Event) :
      enabled s e = (UploadChart.chart.selectHandler (config s).1 (signal e)).isSome := by
    cases s <;> cases e <;> rfl
  exact fun s d i => finiteAgreement s (classify d i)

theorem in_state_iff_active_path : activePathAgreement := by
  intro s n; cases s <;> cases n <;> rfl

theorem cancel_from_every_live_phase : parentCancel := by intro s; cases s <;> decide

theorem effect_trace_erases_to_actions : effectTrace := by
  apply machine.runEffects_erase
  intro s before i next after a
  cases a <;> rfl

theorem pause_resume_timer_arguments : pauseResumeTimers := by
  intro s d t waiting fresh
  cases s <;> simp_all [config, emittedEffects, stepInput, classify, update, enabled,
    stepResult, Actions.toList, bindEffect]

theorem stale_timeout_emits_no_effects : staleTimeoutEffects := by
  intro s d t stale
  obtain ⟨state, data, quiet⟩ := stale_timeout_ignored s d t stale
  exact ⟨state, data, by simp [emittedEffects, quiet]⟩

theorem typed_fixture_partition : fixturePartition := by
  intro s d i
  exact ⟨_, LeanGoFsm.Fintype.complete (Fixtures.classifyCase s d i), fun _ => eq_comm, Fixtures.guard_agreement s d i⟩

theorem explanation_erases : explanationErases := fun _ _ _ => ⟨rfl, rfl⟩

theorem exact_rejection : exactRejection := by
  intro s d i code
  have ignored := (ignore s).2.2
  cases h : enabled s (eventKind i) <;> cases i <;> simp only [eventKind] at h <;>
    cases code <;> simp [explainInput, rejectionReason, reasonApplies, enabledInput, classify, eventKind, h]
    <;> (repeat' split) <;> simp_all [UInt64.lt_iff_toNat_lt, ← UInt64.toNat_inj] <;> first | omega | grind

theorem rejection_is_quiet : rejectionIsQuiet := by
  intro s d i rejected
  have denied : enabledInput s d i = false := by
    cases h : enabledInput s d i with
    | false => rfl
    | true => exact (rejected ((exact_rejection s d i .None).mpr h)).elim
  have quiet (s : State) (e : Event) : enabled s e = false →
      (stepResult s e).state = s ∧ (stepResult s e).actions.toList = [] := by
    cases s <;> cases e <;> decide
  obtain ⟨same, silent⟩ := quiet s (classify d i) denied
  change enabled s (classify d i) = false at denied
  simp [explainInput, stepInput, update, explainedEffects, denied, same, silent]

end UploadProofs

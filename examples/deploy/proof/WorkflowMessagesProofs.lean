import WorkflowMessages

namespace WorkflowMessages.Proofs

theorem causal : Contract.causal := by
  intro s k changed
  cases h : s.sent k with
  | none => simp [consume,h] at changed
  | some m =>
    by_cases valid : k = m.key ∧ ready s m
    · have step : consume s k =
        {s with state := (Deploy.step s.state m.event).1, applied := s.applied ++ [k], effects := s.effects ++ (Deploy.step s.state m.event).2} := by simp only [consume,h,ite_eq_left valid]
      obtain ⟨key, dest, admitted, fresh, dep⟩ := valid
      rw [step]
      refine ⟨m, rfl, key, dest, key.symm ▸ admitted, key.symm ▸ fresh, ?_, rfl, rfl⟩
      intro p hp
      simpa [hp] using dep
    · simp [consume,h,valid] at changed

private theorem retained (s : Inbox) (k : String) (keys : List String)
    (mem : k ∈ s.applied) : k ∈ (run s keys).applied := by
  induction keys generalizing s with
  | nil => exact mem
  | cons key keys ih =>
    apply ih
    by_cases h : consume s key = s
    · rwa [h]
    · obtain ⟨_, _, _, _, _, _, _, applied, _⟩ := causal s key h
      rw [applied]
      exact List.mem_append_left _ mem

theorem redelivery : Contract.once := by
  intro s k later h
  obtain ⟨_, _, _, _, _, _, _, applied, _⟩ := causal s k h
  have mem := retained (consume s k) k later (by simp [applied])
  dsimp only
  apply Classical.byContradiction
  intro changed
  obtain ⟨m, _, key, _, _, fresh, _⟩ := causal _ _ changed
  exact fresh mem

end WorkflowMessages.Proofs

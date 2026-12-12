import OrderJournal

namespace OrderJournal.Proofs
open Order

theorem checkpoint : Contract.cut := by
  intro s pre post
  simp [replay]

theorem dispatch : Contract.agreement := by
  intro s events
  induction events generalizing s with
  | nil => simp [replay, LeanGoFsm.Machine.runFrom]
  | cons e es ih =>
    obtain ⟨v, obs⟩ := ih (commit s e)
    change (replay (commit s e) es).version = _ ∧ _
    constructor
    · rw [v]; simp only [commit, List.length_cons]; omega
    · change ((replay (commit s e) es).state, (replay (commit s e) es).effects.map Prod.snd) = _
      rw [obs]
      have eq : ((stepResult s.state e).state, (stepResult s.state e).actions.toList) = step s.state e := by
        cases s.state <;> cases e <;> rfl
      have hs := congrArg Prod.fst eq
      have ha := congrArg Prod.snd eq
      dsimp only at hs ha
      simp [commit, LeanGoFsm.Machine.runFrom, hs, ha, List.map_map, Function.comp_def]
      exact ⟨rfl, rfl⟩

end OrderJournal.Proofs

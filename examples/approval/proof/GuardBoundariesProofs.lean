import GuardBoundaries

namespace GuardBoundaries.Proofs

theorem coverage : Contract.coverage := by
  intro top cs x hx
  induction cs with
  | nil => exact ⟨0, by simp [points], Nat.zero_le _, by simp⟩
  | cons c rest ih =>
    obtain ⟨y,member,le,agree⟩ := ih
    by_cases he : x = c
    · exact ⟨x, by simp [points, he], Nat.le_refl _, by simp [same]⟩
    by_cases splitAt : y ≤ c ∧ c < x
    · refine ⟨c+1, ?_, by omega, ?_⟩
      · simp [points, Nat.min_eq_left (show c+1 ≤ top by omega)]
      · intro k hk
        rcases List.mem_cons.mp hk with rfl | h
        · unfold same; omega
        · have a := agree k h
          unfold same at *
          omega
    · refine ⟨y, by simp [points, member], le, ?_⟩
      intro k hk
      rcases List.mem_cons.mp hk with rfl | h
      · unfold same; omega
      · exact agree k h

theorem classification : Contract.classification := by
  intro x y c h op
  unfold same at h
  cases op <;> simp only [test, decide_eq_decide] <;> omega

theorem rangeSafe : Contract.rangeSafe := by
  intro top cs bound y hy
  induction cs with
  | nil => simp [points] at hy; omega
  | cons c rest ih =>
    have le := bound c (by simp)
    simp only [points, List.mem_cons] at hy
    rcases hy with rfl | rfl | rfl | tail
    · exact le
    · omega
    · omega
    · exact ih (fun k h => bound k (by simp [h])) tail

theorem vector : Contract.vector := by
  intro top guards x h
  obtain ⟨y, member, _, agree⟩ := coverage top (guards.map Prod.fst) x h
  refine ⟨y, member, List.map_congr_left ?_⟩
  intro g hg
  exact classification x y g.1 (agree g.1 (List.mem_map.mpr ⟨g,hg,rfl⟩)) g.2

end GuardBoundaries.Proofs

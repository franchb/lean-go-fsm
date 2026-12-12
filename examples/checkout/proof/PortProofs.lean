import Ports

namespace Ports.Proofs

theorem compatible : Contract.compatible := by
  intro m h
  cases k : m.kind with
  | pack => exact .inl ⟨k, by simpa [produces,k] using h⟩
  | ship =>
    simp only [produces,k] at h
    obtain ⟨n,hn⟩ := h
    exact .inr ⟨k, by simp [hn]⟩

private theorem member {p xs} (h : Local p xs) : ∀ m ∈ xs, p m := by
  induction h with
  | start => simp
  | append _ ok _ _ ih =>
    intro m hm
    simp at hm
    rcases hm with old | rfl
    · exact ih m old
    · exact ok

theorem projections : Contract.projections := by
  intro sent applied h
  induction h with
  | start => exact ⟨.start,.start⟩
  | send _ ok ord fresh ih => exact ⟨.append ih.1 ok ord fresh, ih.2⟩
  | receive _ prior ord fresh ih =>
    exact ⟨ih.1, .append ih.2 (compatible _ (member ih.1 _ prior)) ord fresh⟩

theorem causal : Contract.causal := by
  intro sent applied h
  induction h with
  | start => simp
  | send _ _ _ _ ih =>
    exact ⟨fun m hm => List.mem_append_left _ (ih.1 m hm), ih.2⟩
  | receive _ prior _ fresh ih =>
    constructor
    · intro m hm
      simp at hm
      rcases hm with old | rfl
      · exact ih.1 m old
      · exact prior
    · simp [List.nodup_append, ih.2]
      exact fun a ha e => fresh (List.mem_map.mpr ⟨a,ha,e⟩)

end Ports.Proofs

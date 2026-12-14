import RunArchive

namespace RunArchive.Proofs

theorem eligible : Contract.eligible := by
  intro r h
  unfold archive
  split <;> simp_all <;> grind

theorem stable : Contract.stable := by
  intro r ops h
  have same (op : Operation) : execute r op = r := by
    cases op with
    | admit input => simp [execute,h]
    | replace raw => simp [execute,h]
    | archive =>
      cases r
      simp_all [execute,archive]
  induction ops with
  | nil => rfl
  | cons op rest ih => simp only [List.foldl_cons,same,ih]

theorem retry : Contract.retry := by
  intro r id
  unfold archive
  split <;> rfl

end RunArchive.Proofs

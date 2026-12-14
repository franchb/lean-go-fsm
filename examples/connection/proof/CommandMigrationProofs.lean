import CommandMigration

namespace CommandMigration.Proofs

theorem dispatch : Contract.dispatch := by
  intro s op
  cases op <;> rfl

theorem trace : Contract.trace := by
  intro s ops
  induction ops generalizing s with
  | nil => rfl
  | cons op ops ih =>
    simp only [List.map_cons, execute, dispatch s op, ih]

end CommandMigration.Proofs

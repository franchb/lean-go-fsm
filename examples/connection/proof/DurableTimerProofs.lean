import DurableTimer

namespace DurableTimer.Proofs

theorem eligibility : Contract.eligibility := by
  intro slot token now idle input
  cases slot with
  | none => simp [fire]
  | some a =>
    simp [fire]
    split <;> simp_all <;> grind

theorem cancelled : Contract.cancelled := by
  intro slot token now idle
  rfl

theorem replaced : Contract.replaced := by
  intro old fresh now idle h
  simp [fire, arm, Nat.ne_of_lt h]

theorem once : Contract.once := by
  intro slot token now idle input h other later ready
  obtain ⟨a, rfl, rfl, due, rfl, rfl⟩ := (eligibility slot token now idle input).mp h
  simp [fire, due]

end DurableTimer.Proofs

import TimerOwnership

namespace TimerOwnership.Proofs

open DurableTimer

theorem exit : Contract.exit := by
  intro active a token now h
  simp [retain, h, fire]

theorem keep : Contract.keep := by
  intro active a h
  simp [retain, h]

theorem reentry : Contract.reentry := by
  intro state i j old fresh now h lt
  have different : (⟨state,i⟩ : SlotOwner) ≠ ⟨state,j⟩ := by
    intro eq
    exact h (congrArg SlotOwner.visit eq)
  simp [retain, different, arm, fire, Nat.ne_of_lt lt]

end TimerOwnership.Proofs

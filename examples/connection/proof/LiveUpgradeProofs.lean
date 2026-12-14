import LiveUpgrade

namespace LiveUpgrade.Proofs

open Connection

theorem preservation : Contract.preservation := by
  intro r h
  simp [upgrade, valid, wrap, h]

theorem future : Contract.future := by
  intro r events
  induction events generalizing r with
  | nil => exact ⟨rfl, [], by simp [upgrade]⟩
  | cons e es ih =>
    have agree : newStep (upgrade r) e = upgrade (oldStep r e) := by rfl
    simp only [List.foldl_cons, agree]
    obtain ⟨same, tail, h⟩ := ih (oldStep r e)
    refine ⟨same, (e, enabled r.snapshot e, (step r.snapshot e).2) :: tail, ?_⟩
    rw [h]
    simp [oldStep]

theorem closed : Contract.closed := by
  intro r events h
  rw [(future r events).1]
  have stays : (events.foldl oldStep r).snapshot = .Closed := by
    induction events generalizing r with
    | nil => exact h
    | cons e es ih =>
      apply ih
      simp only [oldStep, h]
      cases e <;> rfl
  simp [upgrade,wrap,stays]

end LiveUpgrade.Proofs

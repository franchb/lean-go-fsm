import OrderOutcomes

namespace OrderOutcomes.Proofs

theorem stored_decision : Contract.storedDecision := by
  intro box c rest head fresh
  unfold lookup at fresh
  simp [consume, head, lookup, List.find?_append, fresh]

theorem saved_step : Contract.savedStep := by
  intro box c rest head
  simp [consume, head, Order.step]

theorem first_decision : Contract.firstDecision := by
  intro box id r found ops
  have kept : lookup (run box ops) id = some r := by
    induction ops generalizing box with
    | nil => exact found
    | cons op ops ih =>
      cases op with
      | admit newID event =>
        apply ih
        unfold admit
        split
        · exact found
        · split <;> exact found
      | consume ok =>
        apply ih
        cases h : box.pending with
        | nil => simpa [consume, h] using found
        | cons c rest =>
          cases ok
          · simpa [consume, h] using found
          · unfold lookup at found
            simp [consume, h, lookup, List.find?_append, found]
  exact ⟨kept, by simp [admit, kept]⟩

theorem failed_save : Contract.failedSave := by
  intro box
  cases head : box.pending <;> simp [consume, head]

end OrderOutcomes.Proofs

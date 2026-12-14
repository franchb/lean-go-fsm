import ConditionalCommand

namespace ConditionalCommand.Proofs

theorem stale : Contract.stale := by
  intro r rev c step h
  cases e : r.receipts.lookup c.id <;> simp [dispatch,e,h]

theorem exclusive : Contract.exclusive := by
  intro r c other first second fresh
  dsimp only
  have inc : (dispatch r r.current c first).1.current.version = r.current.version+1 := by
    simp [dispatch, fresh]
  refine ⟨inc, stale _ _ _ _ ?_⟩
  intro eq
  rw [eq] at inc
  omega

theorem idempotent : Contract.idempotent := by
  intro r c reply rev step h
  simp [dispatch,h]

end ConditionalCommand.Proofs

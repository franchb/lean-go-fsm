import Transactional
namespace Transactional.Proofs
open Connection

private theorem dispatch (s : State) (e : Event) :
    (stepResult s e).state = (step s e).1 ∧
    (stepResult s e).actions.toList = (step s e).2 := by
  cases s <;> cases e <;> exact ⟨rfl,rfl⟩

theorem refines : Contract.refines := by
  intro rows id k
  cases h : (rows id).fifo with
  | nil => by_cases he : k = id <;> simp [postgres, sqlite, he, h]
  | cons c cs =>
    obtain ⟨hs,ha⟩ := dispatch (rows id).state c.event
    simp [postgres,sqlite,h,hs,ha]

theorem rollback : Contract.rollback := by
  intro rows id locked save failed
  cases h : (rows id).fifo <;> simp [postgres,h,failed]

theorem lease : Contract.lease := by
  intro l token now a rest
  unfold acknowledge
  split
  · simp_all
  next h =>
    simp only [h, iff_false]
    intro same
    have := congrArg List.length same
    simp at this

end Transactional.Proofs

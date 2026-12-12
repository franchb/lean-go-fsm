import Portable

namespace Portable.Proofs

theorem agreement : Contract.agreement := by
  intro step rows id save
  funext k
  cases save <;> by_cases hk : k = id <;> cases h : (rows id).pending <;>
    simp [locked, immediate, hk, h]

theorem fifo : Contract.fifo := by
  intro step rows id c tail h
  simp [locked, h, commit]
  intro k hk
  simp [hk]

theorem rollback : Contract.rollback := by
  intro step rows id owns save h
  constructor
  · cases hp : (rows id).pending <;> simp [locked, h, hp]
  · funext k
    simp [immediate]

theorem live : Contract.live := by
  intro head key token now tail
  unfold ack
  split
  · simp_all
  · simp_all

end Portable.Proofs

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

theorem isolation : Contract.isolation := by
  intro q id c tail free head
  simp [consume, eligible, attempt, free, head]
  intro k hk
  simp [hk]

theorem noOvertake : Contract.noOvertake := by
  intro q id cmd blocked
  constructor
  · intro handler
    simp [attempt, blocked]
  · intro other h
    simp [retry, blocked, Ne.symm h]

theorem bypass : Contract.bypass := by
  intro q id cmd next step rest blocked free nonempty
  have different : id ≠ next := by
    intro h
    subst next
    simp [free] at blocked
  cases head : (q.rows next).pending with
  | nil => contradiction
  | cons c tail =>
    simp [consume, eligible, attempt, blocked, free, head]
    rw [agreement step q.rows next true]
    simp [immediate, different]

theorem recovery : Contract.recovery := by
  intro q id c tail step free head
  have restored : retry (consume q [id] none) id c.id = q := by
    have clear : (fun k => if k = id then none else if k = id then some c.id else q.blocked k) = q.blocked := by
      funext k
      by_cases h : k = id <;> simp [h, free]
    simp [retry, consume, eligible, attempt, free, head, clear]
  dsimp only
  rw [restored]
  simp [consume, eligible, attempt, free, head]
  rw [agreement step q.rows id true]
  simp [immediate, head, commit]

end Portable.Proofs

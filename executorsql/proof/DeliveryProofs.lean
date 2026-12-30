import DeliveryContract

namespace DeliveryProofs
open DeliveryModel DeliveryContract ExecutorDelivery

theorem exclusive : ownership := by
  have exactKey : ∀ q c now, authorized q c now = true ↔
      q.pending.head? = some c.key ∧ c.epoch = q.epoch ∧ now < q.expires := by
    intro q c now
    simp [authorized,current]
  refine ⟨exactKey,?_⟩
  rintro q ⟨ak,ae⟩ ⟨bk,be⟩ now left right
  obtain ⟨ha,ea,_⟩ := (exactKey _ _ _).mp left
  obtain ⟨hb,eb,_⟩ := (exactKey _ _ _).mp right
  have k : ak = bk := Option.some.inj (ha.symm.trans hb)
  have g : ae = be := ea.trans eb.symm
  rw [k,g]

theorem fence : transfer := by
  rintro ⟨xs,g,expiry⟩ now deadline later c success
  cases xs with
  | nil => contradiction
  | cons h rest =>
    simp only [claim] at success
    split at success
    · rename_i ready
      simp only [available,Bool.and_eq_true,decide_eq_true_eq] at ready
      cases success
      refine ⟨ready.1.1,rfl,rfl,ready.2,(exclusive.1 _ _ _).mpr ⟨rfl,rfl,ready.1.2⟩,?_,?_⟩
      · intro old t past
        have ne : old.epoch ≠ g+1 := fun h => UInt64.lt_irrefl _ (UInt64.lt_of_le_of_lt (h ▸ past) ready.2)
        simp [authorized,current,ne]
      · intro t d busy
        have blocked : ¬deadline ≤ t := fun le => UInt64.lt_irrefl _ (UInt64.lt_of_le_of_lt le busy)
        simp [claim,available,blocked]
    · contradiction

theorem exactAck : advancement := by
  intro q c now
  constructor
  · intro invalid
    simp [ack,invalid]
  · intro valid
    obtain ⟨head,_,_⟩ := (exclusive.1 _ _ _).mp valid
    rw [ack,ite_eq_left valid]
    constructor
    · cases h : q.pending <;> simp [h] at head
      simp [head]
    · intro t
      simp [authorized,current]

theorem scheduledHead : retryAdmission := by
  intro s now deadline
  constructor
  · intro blocked
    have denied : canRun s now = false := by
      rcases blocked with park | early | ⟨nz,limit⟩
      · cases h : s.parked with
        | none => contradiction
        | some t => simp [canRun,h,permitted]
      · have e : ¬s.ready ≤ now := fun le => UInt64.lt_irrefl _ (UInt64.lt_of_le_of_lt le early)
        simp [canRun,permitted,available,e]
      · simp [canRun,nz,Nat.not_lt.mpr limit]
    simp [chooseWork,acquire,denied,Option.or]
  · intro next t ok
    unfold acquire at ok
    split at ok
    · rename_i enabled
      obtain ⟨⟨q,u⟩,won,eq⟩ := Option.map_eq_some_iff.mp ok
      have h := fence s.queue now deadline q u won
      cases eq
      refine ⟨h.2.2.1,h.2.1,rfl,?_⟩
      have cap := (Bool.and_eq_true _ _).mp enabled
      rcases of_decide_eq_true cap.2 with zero | within
      · exact .inl zero
      · exact .inr within
    · contradiction

theorem reportFailure : failureBoundary := by
  intro s c now due stop
  cases h : authorized s.queue c now
  · simp [retryHead,h]
  · simp only [retryHead,h,↓reduceIte]
    split
    · rename_i park
      rcases park with yes | lim
      · simp [authorized,current,yes]
      · simp [authorized,current,Nat.not_lt.mpr lim]
    · rename_i later
      simp [later,authorized,current]

theorem requeueTicket : requeueSafety := by
  intro s ticket
  have completed : ∀ c now, authorized s.queue c now = true →
      requeue (finish s c now) ticket = finish s c now := by
    intro c now ok
    simp [finish,ok,requeue]
  refine ⟨?_,?_,?_,completed⟩
  · unfold requeue
    split <;> rfl
  · intro different
    simp [requeue,different]
  · intro same
    simp [requeue,same]

end DeliveryProofs

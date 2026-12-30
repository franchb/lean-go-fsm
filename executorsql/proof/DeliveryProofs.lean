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

end DeliveryProofs

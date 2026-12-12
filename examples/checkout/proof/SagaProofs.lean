import Saga
namespace Saga.Proofs

private theorem invariant (r : Rollback) (keys : List String) :
    (run r keys).done ++ (run r keys).pending = r.done ++ r.pending := by
  induction keys generalizing r with
  | nil => rfl
  | cons k ks ih =>
    change (run (ack r k) ks).done ++ (run (ack r k) ks).pending = _
    rw [ih]
    unfold ack
    split
    · rfl
    · split <;> simp_all

theorem reverse_order : Contract.reverseOrder := by
  intro confirmed keys
  simpa [fail] using invariant (fail confirmed) keys

theorem no_duplicate : Contract.noDuplicate := by
  intro confirmed keys h
  have a := h.perm (List.reverse_perm confirmed).symm
  rw [← reverse_order confirmed keys] at a
  exact (List.nodup_append.mp a).1

theorem matching_only : Contract.matchingOnly := by
  intro r key h
  cases e : r.pending <;> simp_all [ack]

private theorem drain (done todo : List String) :
    run ⟨done,todo⟩ todo = ⟨done ++ todo, []⟩ := by
  induction todo generalizing done with
  | nil => simp [run]
  | cons x xs ih =>
    change run (ack ⟨done,x::xs⟩ x) xs = _
    simp [ack, ih]

theorem complete : Contract.complete := by
  intro confirmed
  simpa [fail] using drain [] confirmed.reverse

end Saga.Proofs

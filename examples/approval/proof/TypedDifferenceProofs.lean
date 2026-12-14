import TypedDifference

namespace TypedDifference.Proofs

private theorem sound (g : Graph) (seen : Nat → Prop) (depth : Nat → Nat) (bound : Nat → Prop)
    (h : certificate g seen depth bound) (v : Nat) (xs : List Nat)
    (atVertex : seen v) (ok : valid g xs)
    (allowed : ∀ n, n ≤ depth v + xs.length → bound n) : agrees g v xs := by
  induction xs generalizing v with
  | nil => trivial
  | cons x xs ih =>
    simp only [List.length_cons] at allowed
    obtain ⟨matchEdge,discovered,dist⟩ := h.2.2 v atVertex x (ok x (by simp)) (allowed _ (by omega))
    refine ⟨matchEdge, ih _ discovered ?_ ?_⟩
    · exact fun k hk => ok k (by simp [hk])
    · intro n hn
      exact allowed n (by omega)

theorem minimal : Contract.minimal := by
  intro g seen depth witness _ _ closed xs ok diff
  apply Nat.le_of_not_gt
  intro shorter
  apply diff
  apply sound g seen depth _ closed g.initial xs closed.1 ok
  intro n hn
  rw [closed.2.1] at hn
  omega

theorem exhaustive : Contract.exhaustive := by
  intro g seen depth h xs ok
  exact sound g seen depth _ h g.initial xs h.1 ok (by simp)

end TypedDifference.Proofs

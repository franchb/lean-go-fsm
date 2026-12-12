import Eventual

namespace Eventual.Proofs
variable {S : Type} {g : Graph S} {a b c : S}

private theorem snoc (p : Path g a b) (e : enabled g b c) : Path g a c := by
  induction p with
  | one h => exact .more h (.one e)
  | more h _ ih => exact .more h (ih e)

private theorem extend (e : enabled g a b) (p : reach g b c) : Path g a c := by
  rcases p with rfl | path
  · exact .one e
  · exact .more e path

private theorem localClear (r : Responds g a) : ¬dead g a ∧ ¬Path g a a := by
  induction r with
  | done h =>
    refine ⟨fun d => h d.1, ?_⟩
    intro loop
    cases loop with
    | one e | more e _ => exact h e.1
  | advance live _ ih =>
    refine ⟨fun d => d.2 live, ?_⟩
    intro loop
    cases loop with
    | one e => exact (ih _ e).2 (.one e)
    | more e p => exact (ih _ e).2 (snoc p e)

private theorem next (r : Responds g a) (e : enabled g a b) : Responds g b := by
  cases r with
  | done h => exact False.elim (h e.1)
  | advance _ all => exact all _ e

theorem sound : Contract.sound := by
  intro S g s h t reachable
  apply localClear
  rcases reachable with rfl | path
  · exact h
  · induction path with
    | one e => exact next h e
    | more e _ ih => exact ih (next h e)

private theorem exhaust (states : List S) (s : S)
    (covers : ∀ t, reach g s t → t ∈ states) (ok : clear g s) : Responds g s := by
  classical
  by_cases pending : g.pending s
  · have self := ok s (.inl rfl)
    have live : ∃ t, enabled g s t := by
      apply Classical.byContradiction
      intro h
      exact self.1 ⟨pending,h⟩
    refine .advance live ?_
    intro t e
    refine exhaust (states.filter (fun x => decide (x ≠ s))) t ?_ ?_
    · intro u p
      have path := extend e p
      refine List.mem_filter.mpr ⟨covers _ (.inr path), decide_eq_true ?_⟩
      intro eq
      subst u
      exact self.2 path
    · exact fun u p => ok u (.inr (extend e p))
  · exact .done pending
termination_by states.length
decreasing_by
  exact List.length_filter_lt_length_iff_exists.mpr ⟨s, covers s (.inl rfl), by simp⟩

theorem complete : Contract.complete := by
  intro S g s states h ok
  exact exhaust states s h ok

end Eventual.Proofs

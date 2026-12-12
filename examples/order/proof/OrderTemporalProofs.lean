import OrderTemporal
namespace OrderTemporal.Proofs

theorem sound : Contract.sound := by
  intro S edges inv goal n
  induction n with
  | zero =>
    intro s h
    simp only [check, Bool.and_eq_true] at h
    exact .finish h.1 h.2
  | succ n ih =>
    intro s h
    cases hg : goal s with
    | true =>
      simp [check, hg] at h
      exact .finish h hg
    | false =>
      simp [check, hg, List.all_eq_true] at h
      exact .advance h.1 hg h.2.1 (fun t ht => ih t (h.2.2 t ht))

theorem complete : Contract.complete := by
  intro S edges inv goal n s h
  induction h with
  | @finish k t safe done => cases k <;> simp [check, safe, done]
  | advance safe live nonempty _ ih =>
    simp [check, safe, live, nonempty, List.all_eq_true]
    exact ih

theorem order_four : Contract.four := by
  constructor
  · intro h
    have test : check next safe OrderContract.terminal 4 .Created = true →
        Order.enabled .Created .Ship = false := by decide +kernel
    exact test (complete _ _ _ _ _ _ (h .Created))
  · intro disabled s
    have test : Order.enabled .Created .Ship = false →
        check next safe OrderContract.terminal 4 s = true := by
      cases s <;> decide +kernel
    exact sound _ _ _ _ _ _ (test disabled)

theorem three_fails : Contract.tight := by
  unfold Contract.tight
  decide +kernel

theorem covers : Contract.covers := by
  intro s t
  have all (e : Order.Event) : e ∈ events := by cases e <;> decide
  simp [next, all]

end OrderTemporal.Proofs

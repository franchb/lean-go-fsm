import EffectTurns

namespace EffectTurns.Proofs

theorem service : Contract.service := by
  intro turns prefixRuns h others
  induction prefixRuns generalizing turns others with
  | nil => rfl
  | cons a tail ih =>
    simp only [List.length_cons, List.cons_append, claims, List.map_cons, List.append_assoc]
    exact congrArg (List.cons a.effect) (ih (fun i => turns (i+1)) _)

theorem redelivery : Contract.redelivery := by
  intro h
  rfl

theorem fifo : Contract.fifo := by
  intro h
  cases e : h.tail <;> simp [remaining,e]

end EffectTurns.Proofs

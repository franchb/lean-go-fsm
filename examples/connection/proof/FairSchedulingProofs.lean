import FairScheduling

namespace FairScheduling.Proofs

theorem boundedService : Contract.boundedService := by
  intro turns before id after
  induction before generalizing turns after with
  | nil => rfl
  | cons a rest ih =>
    simp only [List.length_cons, List.cons_append, serve, advance, List.append_assoc]
    exact congrArg (List.cons a) (ih (fun n => turns (n+1)) _)

theorem rotation : Contract.rotation := by
  intro turns a b rest
  exact boundedService turns [a] b rest

end FairScheduling.Proofs

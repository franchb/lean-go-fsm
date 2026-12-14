import TypedRaces

namespace TypedRaces.Proofs

theorem retry : Contract.retry := by
  intro r id i fresh
  simp [send,fresh]

theorem conflict : Contract.conflict := by
  intro r id a b fresh diff
  simp [send,fresh,diff]

theorem serial : Contract.serial := by
  intro r a b order x y
  cases order <;> simp [race,send,x,y,serialResult,WorkflowAdapter.adapt,Upload.explainInput,UploadContract.emittedEffects]

end TypedRaces.Proofs

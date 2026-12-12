import OrderConformance
import OrderOutcomeProofs

namespace OrderConformance.Proofs
open Order LeanGoFsm

theorem partition : Contract.partition := by
  intro xs full s reachable e b
  simp [selected, full s reachable e]

theorem races : Contract.races := by
  intro xs full s reachable a b
  have covered (x y : Event) : (s, x, y) ∈ pairs xs :=
    List.mem_flatMap.mpr ⟨(s, x), full s reachable x,
      List.mem_map.mpr ⟨y, Fintype.complete y, rfl⟩⟩
  exact ⟨covered a b, covered b a, full _ (.next reachable a) b, full _ (.next reachable b) a⟩

theorem size : Contract.size := by
  refine ⟨?_, by decide +kernel, by decide +kernel⟩
  intro s _ e
  cases s <;> cases e <;> decide +kernel

theorem retry : Contract.retry := by
  intro xs full box c rest reachable head fresh
  have found := (OrderOutcomes.Proofs.stored_decision box c rest head fresh).1
  exact ⟨full _ reachable _, (OrderOutcomes.Proofs.first_decision _ _ _ found []).2⟩

end OrderConformance.Proofs

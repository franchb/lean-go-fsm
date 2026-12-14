import TimerFIFO

namespace TimerFIFO.Proofs

theorem service : Contract.service := by
  intro arrivals before g after
  induction before generalizing arrivals after with
  | nil => rfl
  | cons h t ih =>
    simp only [reserve, List.length_cons, List.map_cons, List.cons_append, serve, List.append_assoc]
    exact congrArg (List.cons (.command h)) (ih (fun i => arrivals (i+1)) _)

theorem invalidated : Contract.invalidated := by
  intro arrivals before g after active h
  rw [service arrivals before g after]
  induction before with
  | nil => simp [emit, h]
  | cons a t ih => simp only [List.map_cons, List.cons_append, List.filterMap_cons, emit, ih]

end TimerFIFO.Proofs

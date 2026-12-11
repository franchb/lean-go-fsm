import ProtocolContract

namespace ProtocolProofs
open LeanGoFsm ProtocolContract

private theorem nearest {c : Statechart L N E A k} {decl leaf e owner rule}
    (h : Nearest decl (c.path leaf) e owner rule) : c.nearestRule leaf e decl = some (owner, rule) := by
  obtain ⟨above, below, path, eligible, deeper⟩ := h
  apply List.findSome?_eq_some_iff.mpr
  refine ⟨below.reverse, owner, above.reverse, ?_, by simp [eligible], ?_⟩
  · simp [path, List.reverse_append, List.reverse_cons, List.append_assoc]
  · intro n hn
    simp [deeper n (List.mem_reverse.mp hn)]

private theorem missed {c : Statechart L N E A k} {decl leaf e}
    (h : ∀ n ∈ c.path leaf, decl n e = none) : c.nearestRule leaf e decl = none := by
  apply List.findSome?_eq_none_iff.mpr
  intro n hn
  simp [h n (List.mem_reverse.mp hn)]

theorem exact_precedence : exactPrecedence := by
  intro L N E A inst k c s e owner rule eligible
  have h : c.selectHandler s.1 e = some (owner, rule) := by
    simp [Statechart.selectHandler, nearest eligible]
  exact ⟨h, by simp [Statechart.step, h]⟩

theorem silent_exact : silentExact := by
  intro L N E A inst k c s e owner eligible
  obtain ⟨chosen, applied⟩ := exact_precedence L N E A k c s e owner _ eligible
  exact ⟨by simp [chosen], applied⟩

theorem nearest_wildcard : nearestWildcard := by
  intro L N E A inst k c s e fallback owner rule noExact declared eligible
  have h : c.selectHandler s.1 e = some (owner, rule) := by
    simp [Statechart.selectHandler, missed noExact, declared, nearest eligible]
  exact ⟨h, by simp [Statechart.step, h]⟩

theorem complete_refusal : completeRefusal := by
  intro L N E A inst k c s e noExact noWildcard
  have h : c.selectHandler s.1 e = none := by
    cases w : c.wildcard with
    | none => simp [Statechart.selectHandler, missed noExact, w]
    | some f => simp [Statechart.selectHandler, missed noExact, w, missed (noWildcard f w)]
  exact ⟨h, by simp [Statechart.step, h]⟩

theorem conservative_trace : conservative := by
  intro L N E A inst k c disabled s es
  have agree (s : Statechart.Config L N k) (e : E) : c.step s e = exactStep c s e := by
    simp [Statechart.step, Statechart.selectHandler, disabled, Statechart.nearestRule, exactStep,
      List.getLast?_eq_head?_reverse, ← List.filterMap_reverse]
    cases (c.path s.1).reverse.findSome? (fun n => (c.handle n e).map (n, ·)) <;> rfl
  induction es generalizing s with
  | nil => rfl
  | cons e es ih => simp [Statechart.runFrom, exactRun, agree, ih]

theorem specialized_step : specializedStep := by
  intro s e
  cases s <;> cases e <;> exact ⟨rfl, rfl⟩

theorem specialized_trace : specializedTrace := by
  refine ⟨rfl, ?_⟩
  intro s es
  have one (s e) : (config (Protocol.step s e).1, (Protocol.step s e).2.map effect) =
      ProtocolChart.chart.step (config s) (signal e) := (specialized_step s e).2
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simp only [List.map_cons, Statechart.runFrom, ← one, Machine.runFrom, List.map_append]
    rw [← ih (Protocol.step s e).1]
    rfl

end ProtocolProofs

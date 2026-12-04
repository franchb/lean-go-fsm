import LeanGoFsm.Inputs

namespace LeanGoFsm.Machine
variable [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A) (p : InputPolicy S D I E)

/-- Attach model-defined arguments to each emitted action while both data values are available. -/
def runEffects (bind : S → D → I → S → D → A → F) (s : S) (d : D) : List I → (S × D) × List F
  | [] => ((s, d), [])
  | i :: rest =>
    let (next, actions) := m.stepInput p s d i
    let (last, later) := runEffects bind next.1 next.2 rest
    (last, actions.map (bind s d i next.1 next.2) ++ later)

/-- Erasing arguments recovers the final state, data and ordered actions from any starting session. -/
theorem runEffects_erase (bind : S → D → I → S → D → A → F) (kind : F → A)
    (erase : ∀ s d i next after a, kind (bind s d i next after a) = a)
    (s : S) (d : D) (inputs : List I) :
    let result := m.runEffects p bind s d inputs
    (result.1, result.2.map kind) = m.runInputs p s d inputs := by
  induction inputs generalizing s d with
  | nil => rfl
  | cons i rest ih =>
    let next := m.stepInput p s d i
    simpa [runEffects, runInputs, next, List.map_append, List.map_map, Function.comp_def, erase]
      using congrArg (fun (r : (S × D) × List A) => (r.1, next.2 ++ r.2)) (ih next.1.1 next.1.2)

end LeanGoFsm.Machine

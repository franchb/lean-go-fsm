namespace LeanGoFsm.Migration

/-- One shared input reports handler availability and the ordered, argument-bearing effects. -/
structure Observation (Effect : Type) where
  enabled : Bool
  effects : List Effect

abbrev Step (Session Input Effect : Type) := Session → Input → Session × Observation Effect

/-- Keep each input's observation, including inputs that emitted no effects. -/
def run (step : Step Session Input Effect) (s : Session) :
    List Input → Session × List (Observation Effect)
  | [] => (s, [])
  | i :: rest =>
    let (next, obs) := step s i
    let (last, later) := run step next rest
    (last, obs :: later)

/-- A model supplies the relation on complete sessions and the proof for one shared input. -/
structure Contract (oldStep : Step Old Input Effect) (newStep : Step New Input Effect)
    (valid : Old → Prop) (migrate : Old → New) (related : Old → New → Prop) : Prop where
  restore : ∀ s, valid s → related s (migrate s)
  dispatch : ∀ o n, related o n → ∀ i,
    related (oldStep o i).1 (newStep n i).1 ∧ (oldStep o i).2 = (newStep n i).2

variable {oldStep : Step Old Input Effect} {newStep : Step New Input Effect}
  {valid : Old → Prop} {migrate : Old → New} {related : Old → New → Prop}

theorem Contract.run_related
    (c : Contract oldStep newStep valid migrate related) (inputs : List Input)
    (o : Old) (n : New) (h : related o n) :
    related (run oldStep o inputs).1 (run newStep n inputs).1 ∧
      (run oldStep o inputs).2 = (run newStep n inputs).2 := by
  induction inputs generalizing o n with
  | nil => exact ⟨h, rfl⟩
  | cons i rest ih =>
    obtain ⟨next, obs⟩ := c.dispatch o n h i
    obtain ⟨last, later⟩ := ih _ _ next
    exact ⟨last, by simp only [run, obs, later]⟩

/-- Every valid restored snapshot agrees for every finite continuation. -/
theorem Contract.after_restore (c : Contract oldStep newStep valid migrate related)
    (s : Old) (h : valid s) (inputs : List Input) :
    related (run oldStep s inputs).1 (run newStep (migrate s) inputs).1 ∧
      (run oldStep s inputs).2 = (run newStep (migrate s) inputs).2 :=
  c.run_related inputs s (migrate s) (c.restore s h)

end LeanGoFsm.Migration

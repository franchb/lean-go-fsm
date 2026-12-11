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

namespace LeanGoFsm.Migration.Explained

/-- Reason IDs belong to the public protocol. Each version can map different
    internal constructors to the same ID. The code is observed before dispatch. -/
structure Observation (Effect Code : Type) extends Migration.Observation Effect where
  reason : Code

abbrev Reason (Session Input Code : Type) := Session → Input → Code

def run (step : Step Session Input Effect) (reason : Reason Session Input Code)
    (s : Session) : List Input → Session × List (Observation Effect Code)
  | [] => (s, [])
  | i :: rest =>
    let (next, obs) := step s i
    let (last, later) := run step reason next rest
    (last, ⟨obs, reason s i⟩ :: later)

structure Contract (oldStep : Step Old Input Effect) (newStep : Step New Input Effect)
    (oldReason : Reason Old Input Code) (newReason : Reason New Input Code)
    (valid : Old → Prop) (migrate : Old → New) (related : Old → New → Prop) : Prop
    extends Migration.Contract oldStep newStep valid migrate related where
  reason_agrees : ∀ o n, related o n → ∀ i, oldReason o i = newReason n i

variable {oldStep : Step Old Input Effect} {newStep : Step New Input Effect}
  {oldReason : Reason Old Input Code} {newReason : Reason New Input Code}
  {valid : Old → Prop} {migrate : Old → New} {related : Old → New → Prop}

theorem erase_run (step : Step S Input Effect) (reason : Reason S Input Code)
    (s : S) (inputs : List Input) :
    ((run step reason s inputs).1, (run step reason s inputs).2.map Observation.toObservation) =
      Migration.run step s inputs := by
  induction inputs generalizing s with
  | nil => rfl
  | cons i rest ih =>
    simp only [run, Migration.run, List.map_cons]
    rw [← ih (step s i).1]

theorem Contract.run_related (c : Contract oldStep newStep oldReason newReason valid migrate related)
    (inputs : List Input) (o : Old) (n : New) (h : related o n) :
    related (run oldStep oldReason o inputs).1 (run newStep newReason n inputs).1 ∧
      (run oldStep oldReason o inputs).2 = (run newStep newReason n inputs).2 := by
  induction inputs generalizing o n with
  | nil => exact ⟨h, rfl⟩
  | cons i rest ih =>
    obtain ⟨next, obs⟩ := c.dispatch o n h i
    obtain ⟨last, later⟩ := ih _ _ next
    exact ⟨last, by simp only [run, obs, c.reason_agrees o n h i, later]⟩

theorem Contract.after_restore (c : Contract oldStep newStep oldReason newReason valid migrate related)
    (s : Old) (hs : valid s) (inputs : List Input) :
    related (run oldStep oldReason s inputs).1 (run newStep newReason (migrate s) inputs).1 ∧
      (run oldStep oldReason s inputs).2 = (run newStep newReason (migrate s) inputs).2 :=
  c.run_related inputs s (migrate s) (c.restore s hs)

end LeanGoFsm.Migration.Explained

import ChildWorkContract

namespace ChildWorkProofs
open ChildWork ChildWorkContract

private theorem inc (id : UInt64) (h : id < 0xffffffffffffffff) : id < id + 1 :=
  UInt64.lt_add_one (UInt64.ne_of_lt h)

theorem fresh_entry : freshEntry := by
  intro s d
  by_cases h : d.attempt < 0xffffffffffffffff <;> cases s <;>
    simp [h, observe, enabledInput, stepInput, classify, enabled, stepResult, Actions.toList, bindEffect, inc]

theorem owned_report : ownedReport := by
  intro s d success id
  by_cases h : id = d.attempt <;> cases s <;> cases success <;>
    simp_all [observe, report, terminal, notify, enabledInput, stepInput, classify, enabled,
      stepResult, Actions.toList, bindEffect]

theorem cancel_exit : cancelExit := by intro d; rfl

theorem exit_retires : exitRetires := by
  intro d i exits
  cases i with
  | Begin =>
    by_cases h : d.attempt < 0xffffffffffffffff <;> simp [stepInput, classify, h, stepResult] at exits
  | Cancel => exact ⟨Or.inr ⟨rfl, by intro h; cases h⟩, rfl⟩
  | Success id | Failure id =>
    by_cases h : id = d.attempt <;>
      simp_all [stepInput, classify, stepResult, observe, Retired, Actions.toList, bindEffect]

private theorem preserved (id : UInt64) (s : State) (d : Data) (i : Input) (old : Retired id s d) :
    Retired id (stepInput s d i).state (stepInput s d i).data := by
  cases i with
  | Begin =>
    by_cases fresh : d.attempt < 0xffffffffffffffff
    · have higher := inc d.attempt fresh
      rcases old with older | ⟨rfl, idle⟩
      · cases s <;> simp [stepInput, classify, fresh, stepResult, enabled, Retired,
          older, UInt64.lt_trans older higher]
      · cases s <;> simp_all [stepInput, classify, stepResult, enabled, Retired]
    · cases s <;> simpa [stepInput, classify, fresh, stepResult] using old
  | Cancel => cases s <;> simp_all [Retired, stepInput, classify, stepResult]
  | Success token | Failure token =>
    by_cases equality : token = d.attempt <;> cases s <;> simp_all [stepInput, classify, stepResult, Retired]

theorem retired_reports_silent : retiredReportsSilent := by
  intro id s d old inputs
  induction inputs generalizing s d with
  | nil =>
    intro success
    have disabled : ¬ (s = .Running ∧ id = d.attempt) := by
      rcases old with older | ⟨_, idle⟩
      · exact fun h => (UInt64.ne_of_lt older) h.2
      · exact fun h => idle h.1
    simpa [runFrom, disabled] using owned_report s d success id
  | cons i rest ih => exact ih _ _ (preserved id s d i old)

end ChildWorkProofs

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
  | Progress own id seq units =>
    cases own <;> by_cases key : id = d.attempt <;> by_cases newer : d.sequence < seq <;>
      simp [stepInput, classify, key, newer, stepResult] at exits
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
    · cases s <;> simpa [stepInput, classify, fresh, stepResult, enabled] using old
  | Progress own token seq units =>
    cases own <;> by_cases key : token = d.attempt <;> by_cases newer : d.sequence < seq <;> cases s <;>
      simpa [Retired, stepInput, classify, key, newer, stepResult, enabled] using old
  | Cancel => cases s <;> simp_all [Retired, stepInput, classify, stepResult, enabled]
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

theorem progress_agreement : progressAgreement := by
  intro s d owner sender id seq units
  by_cases own : owner = sender <;> by_cases key : id = d.attempt <;>
    by_cases newer : d.sequence < seq <;> cases s <;>
    simp [progressInput, observe, enabledInput, stepInput, classify, own, key, newer,
      enabled, stepResult, Actions.toList]

theorem restore_save (s : Session) : restore (save s) = s := rfl

theorem persistence_round_trip : persistenceRoundTrip := restore_save

theorem progress_after_restore : progressAfterRestore := by
  intro s d inputs owner sender id seq units
  rw [restore_save]
  obtain ⟨control, after⟩ := runFrom s d inputs
  have h := progress_agreement control after owner sender id seq units
  by_cases good : control = .Running ∧ owner = sender ∧ id = after.attempt ∧ after.sequence < seq
  · simp only [good] at h ⊢
    exact h.2
  · simp only [good, ↓reduceIte] at h ⊢
    exact h.2

theorem retired_progress_silent : retiredProgressSilent := by
  intro id s d retired inputs
  induction inputs generalizing s d with
  | cons i rest ih => exact ih _ _ (preserved id s d i retired)
  | nil =>
    intro owner sender seq units
    have impossible : ¬ (s = .Running ∧ owner = sender ∧ id = d.attempt ∧ d.sequence < seq) := by
      rintro ⟨active, _, key, _⟩
      rcases retired with older | ⟨_, idle⟩
      · exact (UInt64.ne_of_lt older) key
      · exact idle active
    have h := progress_agreement s d owner sender id seq units
    simp only [impossible, ↓reduceIte] at h
    exact h.2

theorem slot_isolation : slotIsolation := by
  constructor
  · intro slots k i j different
    simp [updateSlot, different]
  · intro slots k id cancel
    by_cases h : liveTicket (slots k) id <;> simp [retireTicket, h]

private theorem stillRetired (k : Address) (id : UInt64) (xs : List (Address × Input))
    (pool : Pool) (old : Retired id (pool k).1 (pool k).2) :
    Retired id (runSlots pool xs k).1 (runSlots pool xs k).2 := by
  induction xs generalizing pool with
  | nil => exact old
  | cons cmd rest ih =>
    rcases cmd with ⟨j,i⟩
    apply ih
    by_cases h : k = j
    · subst j
      simpa [updateSlot, observe] using preserved id (pool k).1 (pool k).2 i old
    · simpa [updateSlot, h] using old

theorem slot_retirement : slotRetirement := by
  intro slots k id cancel success xs later
  have live := (slot_isolation.2 slots k id cancel).mp success
  have old : Retired id ((retireTicket slots k id cancel).2 k).1
      ((retireTicket slots k id cancel).2 k).2 := by
    rw [retireTicket, ite_eq_left live]
    obtain ⟨active, key⟩ := live
    cases cancel <;> simp [updateSlot, active, observe, stepInput, classify, key,
      enabled, stepResult, Retired]
  have h := stillRetired k id xs _ old
  let after := runSlots (retireTicket slots k id cancel).2 xs
  have inactive : ¬ liveTicket (after k) id := by
    rintro ⟨active, key⟩
    rcases h with older | ⟨_,idle⟩
    · exact (UInt64.ne_of_lt older) key.symm
    · exact idle active
  unfold retireTicket
  exact ite_eq_right inactive

end ChildWorkProofs

import RecurringContract

namespace RecurringProofs
open Recurring RecurringContract

private theorem fits (now delta : UInt64) :
    fitsTick now delta = true ↔ now.toNat + delta.toNat < UInt64.size := by
  simp only [fitsTick, decide_eq_true_eq, UInt64.le_iff_toNat_le, UInt64.toNat_add]
  have hn := now.toNat_lt
  have hd := delta.toNat_lt
  change _ ≤ _ % 18446744073709551616 ↔ _ < 18446744073709551616
  omega

theorem entry_exit : entryExit := by
  constructor
  · intro s d now p
    by_cases z : p = 0 <;> by_cases a : d.activation < limit <;>
      by_cases n : now.toNat + p.toNat < UInt64.size <;> cases s <;>
      simp [observe, stepInput, enter, canArm, armed, result, stepResult, Actions.toList, fits, z, a, n]
  · intro s d
    cases s <;> rfl

private theorem advance_nat (due p now : UInt64) (hp : 0 < p) (hd : due ≤ now) :
    now.toNat + (advanceBy due p now).toNat = nextDue due.toNat p.toNat now.toNat := by
  have positive : 0 < p.toNat := UInt64.lt_iff_toNat_lt.mp hp
  have le := UInt64.le_iff_toNat_le.mp hd
  have sub := UInt64.toNat_sub_of_le now due hd
  have rem := Nat.mod_lt (now.toNat - due.toNat) positive
  have small : (now - due) % p ≤ p := UInt64.le_iff_toNat_le.mpr (by
    rw [UInt64.toNat_mod, sub]; omega)
  rw [advanceBy, UInt64.toNat_sub_of_le _ _ small, UInt64.toNat_mod, sub]
  have div := Nat.mod_add_div (now.toNat - due.toNat) p.toNat
  rw [Nat.mul_comm p.toNat] at div
  simp only [nextDue, Nat.add_mul, Nat.one_mul]
  omega

theorem delivery_spec : delivery := by
  intro s d a slot now
  cases s with
  | Inactive => rfl
  | Armed =>
    by_cases eligible : a = d.activation ∧ slot = d.due ∧ d.due ≤ now ∧ 0 < d.period
    · rcases eligible with ⟨rfl, rfl, due, pos⟩
      have step := advance_nat d.due d.period now pos due
      by_cases fit : nextDue d.due.toNat d.period.toNat now.toNat < UInt64.size
      · have equal : now + advanceBy d.due d.period now =
            UInt64.ofNat (nextDue d.due.toNat d.period.toNat now.toNat) := by
          apply UInt64.toNat_inj.mp
          rw [UInt64.toNat_add, step, Nat.mod_eq_of_lt fit]
          exact (UInt64.toNat_ofNat_of_lt fit).symm
        simp [observe, stepInput, deliver, advance, Recurring.eligible, armed, occurrenceDue, result, stepResult, Actions.toList, due, pos,
          fits, step, fit, equal]
      · simp [observe, stepInput, deliver, advance, Recurring.eligible, armed, occurrenceDue, result, stepResult, Actions.toList, due, pos,
          fits, step, fit]
    · by_cases ha : a = d.activation <;> by_cases hs : slot = d.due <;> by_cases hd : d.due ≤ now <;>
        by_cases hp : 0 < d.period <;>
        simp [observe, stepInput, deliver, Recurring.eligible, armed, occurrenceDue, result, stepResult, Actions.toList, ha, hs, hd, hp] at eligible ⊢

private theorem next_on_grid (origin k due p now : Nat) (grid : due = origin + k * p)
    (positive : 0 < p) (reached : due ≤ now) :
    now < nextDue due p now ∧ (∃ j, nextDue due p now = origin + j * p) ∧
    ∀ j, now < origin + j * p → nextDue due p now ≤ origin + j * p := by
  let q := (now - due) / p
  have div : (now - due) % p + q * p = now - due := by
    simpa [q, Nat.mul_comm p] using Nat.mod_add_div (now - due) p
  have rem := Nat.mod_lt (now - due) positive
  have next : nextDue due p now = origin + (k + q + 1) * p := by
    simp [nextDue, q, grid, Nat.add_mul, Nat.add_assoc]
  rw [next]
  have bounds : origin + (k + q) * p ≤ now ∧ now < origin + (k + q + 1) * p := by
    simp only [Nat.add_mul, Nat.one_mul]; omega
  refine ⟨bounds.2, ⟨_, rfl⟩, ?_⟩
  intro j later
  have h : k + q < j := by
    by_cases h : j ≤ k + q
    · have := Nat.mul_le_mul_right p h
      omega
    · omega
  exact Nat.add_le_add_left (Nat.mul_le_mul_right p h) _

theorem cadence_preserved : cadence := by
  intro d a slot now origin k grid
  simp only
  rw [delivery_spec]
  split
  · rename_i eligible
    dsimp only
    split
    · rename_i fit
      intro _
      change now.toNat < (UInt64.ofNat _).toNat ∧ _
      rw [show (UInt64.ofNat (nextDue d.due.toNat d.period.toNat now.toNat)).toNat = _ from
        UInt64.toNat_ofNat_of_lt fit]
      exact next_on_grid _ _ _ _ _ grid (UInt64.lt_iff_toNat_lt.mp eligible.2.2.2.2)
        (UInt64.le_iff_toNat_le.mp eligible.2.2.2.1)
    · simp
  · simp

private def retired (a slot : UInt64) (s : State) (d : Data) :=
  a < d.activation ∨ (a = d.activation ∧ (s = .Inactive ∨ slot < d.due))

private theorem stays_retired (a slot : UInt64) (s : State) (d : Data) (i : Input)
    (old : retired a slot s d) : retired a slot (observe s d i).1.1 (observe s d i).1.2 := by
  cases i with
  | Enter now p =>
    rw [entry_exit.1]
    split
    · exact old
    · split
      · exact old
      · split
        · rename_i canArm
          have inc := UInt64.lt_add_one (UInt64.ne_of_lt canArm.1)
          rcases old with lt | ⟨rfl, _⟩
          · exact Or.inl (UInt64.lt_trans lt inc)
          · exact Or.inl inc
        · exact old
  | Exit =>
    rw [entry_exit.2]
    rcases old with lt | ⟨eq, _⟩
    · exact Or.inl lt
    · exact Or.inr ⟨eq, Or.inl rfl⟩
  | Deliver id due now =>
    rw [delivery_spec]
    split
    · rename_i eligible
      dsimp only
      split
      · rename_i fit
        rcases eligible with ⟨rfl, _, _, reached, positive⟩
        have later := (next_on_grid d.due.toNat 0 _ _ _ (by simp)
          (UInt64.lt_iff_toNat_lt.mp positive) (UInt64.le_iff_toNat_le.mp reached)).1
        rcases old with lt | ⟨eq, idle | past⟩
        · exact Or.inl lt
        · cases idle
        · refine Or.inr ⟨eq, Or.inr (UInt64.lt_iff_toNat_lt.mpr ?_)⟩
          change slot.toNat < (UInt64.ofNat _).toNat
          rw [show (UInt64.ofNat _).toNat = _ from UInt64.toNat_ofNat_of_lt fit]
          exact Nat.lt_trans (Nat.lt_of_lt_of_le (UInt64.lt_iff_toNat_lt.mp past)
            (UInt64.le_iff_toNat_le.mp reached)) later
      · exact old
    · exact old

private theorem run_retired (a slot : UInt64) (s : State) (d : Data) (inputs : List Input)
    (old : retired a slot s d) : retired a slot (run s d inputs).1.1 (run s d inputs).1.2 := by
  induction inputs generalizing s d with
  | nil => exact old
  | cons i rest ih => exact ih _ _ (stays_retired a slot s d i old)

private theorem retired_silent (a slot : UInt64) (s : State) (d : Data) (now : UInt64)
    (old : retired a slot s d) : observe s d (.Deliver a slot now) = ((s, d), []) := by
  rw [delivery_spec, ite_eq_right]
  intro ⟨active, act, due, _, _⟩
  rcases old with lt | ⟨_, idle | past⟩
  · exact UInt64.ne_of_lt lt act
  · simp_all
  · exact UInt64.ne_of_lt past due

theorem no_duplicate : noDuplicate := by
  intro s d a slot now fired future later
  dsimp only
  apply retired_silent
  apply run_retired
  rw [delivery_spec] at fired ⊢
  split at fired <;> rename_i eligible
  · rw [ite_eq_left eligible]
    dsimp only at fired ⊢
    split at fired <;> rename_i fit
    · rw [ite_eq_left fit]
      rcases eligible with ⟨_, rfl, rfl, reached, positive⟩
      refine Or.inr ⟨rfl, Or.inr (UInt64.lt_iff_toNat_lt.mpr ?_)⟩
      change d.due.toNat < (UInt64.ofNat _).toNat
      rw [show (UInt64.ofNat _).toNat = _ from UInt64.toNat_ofNat_of_lt fit]
      exact Nat.lt_of_le_of_lt (UInt64.le_iff_toNat_le.mp reached)
        (next_on_grid d.due.toNat 0 _ _ _ (by simp)
          (UInt64.lt_iff_toNat_lt.mp positive) (UInt64.le_iff_toNat_le.mp reached)).1
    · cases fired
  · cases fired

theorem exit_retires : exitRetires := by
  intro s d slot future later
  dsimp only
  rw [entry_exit.2]
  apply retired_silent
  apply run_retired
  exact Or.inr ⟨rfl, Or.inl rfl⟩

theorem restore_preserves : restorePreserves := by intro s d future; rfl

end RecurringProofs

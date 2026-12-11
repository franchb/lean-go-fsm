import NamedDeadlineContract
import OneShotProofs

namespace NamedDeadlineProofs
open NamedDeadlines NamedDeadlineContract

theorem siblings_preserved : siblings := by
  intro s new other different
  have distinct : other ≠ new := fun eq => different (congrArg Row.key eq)
  simp [arm, without, different]
  split <;> simp [different, distinct]

theorem replace_key : replaceKey := by
  intro s new fresh
  simp [arm, without, fresh, List.filter_filter]

theorem exit_scope : exitScope := by
  intro s o row
  simp [leave]

private theorem first_none (rows : List Row) : first rows = none ↔ rows = [] := by
  cases rows with
  | nil => simp [first]
  | cons r rs =>
    cases h : first rs with
    | none => simp [first, h]
    | some a => by_cases e : precedes r a <;> simp [first, h, e]

private theorem earlier_trans {a b c : Row} (h : precedes a b) (i : precedes b c) :
    precedes a c := by
  unfold precedes at *
  simp only [UInt64.lt_iff_toNat_lt, UInt64.le_iff_toNat_le, ← UInt64.toNat_inj] at *
  omega

private theorem earlier_flip {a b : Row} (h : ¬precedes a b) : precedes b a := by
  unfold precedes at *
  simp only [UInt64.lt_iff_toNat_lt, UInt64.le_iff_toNat_le, ← UInt64.toNat_inj] at *
  omega

private theorem first_min {rs : List Row} {a : Row} (h : first rs = some a) :
    a ∈ rs ∧ ∀ r ∈ rs, precedes a r := by
  induction rs generalizing a with
  | nil => simp [first] at h
  | cons b bs ih =>
    cases next : first bs with
    | none =>
      have empty := (first_none _).mp next
      subst bs
      simp [first] at h
      subst a
      simp [precedes]
    | some c =>
      obtain ⟨mem, least⟩ := ih next
      by_cases before : precedes b c
      · simp [first, next, before] at h
        subst a
        refine ⟨by simp, ?_⟩
        intro r hr
        rcases List.mem_cons.mp hr with eq | rest
        · simp [eq, precedes]
        · exact earlier_trans before (least r rest)
      · simp [first, next, before] at h
        subst a
        refine ⟨List.mem_cons_of_mem _ mem, ?_⟩
        intro r hr
        rcases List.mem_cons.mp hr with eq | rest
        · exact eq ▸ earlier_flip before
        · exact least r rest

theorem earliest_due : earliest := by
  intro rows
  refine ⟨first_none rows, ?_⟩
  intro selected found
  obtain ⟨mem, least⟩ := first_min found
  refine ⟨mem, ?_⟩
  intro r hr
  have order := least r hr
  unfold precedes at order
  simp only [UInt64.lt_iff_toNat_lt, UInt64.le_iff_toNat_le, ← UInt64.toNat_inj] at *
  omega

theorem delivery_exact : delivery := by
  intro s key gen now
  cases h : first s.rows with
  | none => simp [consume, h]
  | some r =>
    have one := OneShotProofs.due_and_owned .Armed ⟨r.generation, r.due⟩ gen now
    by_cases g : gen = r.generation
    · subst gen
      by_cases d : r.due ≤ now <;> simp [d] at one <;> simp [consume, h, one, d]
      all_goals split <;> rfl
    · have ne := Ne.symm g
      simp [g] at one
      simp [consume, h, one, ne]

-- An absent token can never return once its generation has been allocated.
private def absent (s : Timers) (key : Key) (g : UInt64) :=
  g ≤ s.high ∧ ∀ r ∈ s.rows, r.key = key → r.generation ≠ g

private theorem absent_without {s key g} (h : absent s key g) (k : Key) :
    absent (without s k) key g := by
  exact ⟨h.1, fun r mem => h.2 r (List.mem_filter.mp mem).1⟩

private theorem absent_step {s key g} (h : absent s key g) (c : Command) :
    absent (step s c).1 key g := by
  cases c with
  | schedule r =>
    dsimp [step, arm]
    split
    · rename_i newer
      refine ⟨UInt64.le_trans h.1 (UInt64.le_of_lt newer), ?_⟩
      intro row mem eq
      rcases List.mem_cons.mp mem with same | kept
      · subst row
        exact Ne.symm (UInt64.ne_of_lt (UInt64.lt_of_le_of_lt h.1 newer))
      · exact h.2 row (List.mem_filter.mp kept).1 eq
    · exact h
  | cancel k => exact absent_without h _
  | exitOwner o => exact ⟨h.1, fun r mem => h.2 r (List.mem_filter.mp mem).1⟩
  | deliver k id now =>
    dsimp [step, consume]
    split
    · exact h
    · split
      · exact absent_without h _
      · exact h

private theorem absent_run {s key g} (h : absent s key g) (cs : List Command) :
    absent (run s cs).1 key g := by
  induction cs generalizing s with
  | nil => exact h
  | cons c cs ih => exact ih (absent_step h c)

private theorem silent {s k g} (h : absent s k g) (now : UInt64) :
    consume s k g now = (s, []) := by
  have spec := delivery_exact s k g now
  cases head : first s.rows with
  | none => simpa [head] using spec
  | some r =>
    have gone := h.2 r (first_min head).1
    have mismatch : ¬(r.key = k ∧ r.generation = g ∧ r.due ≤ now) :=
      fun ok => gone ok.1 ok.2.1
    simpa [head, mismatch] using spec

theorem obsolete_after_firing : retired := by
  intro s key gen now bounded fired cmds later
  have spec := delivery_exact s key gen now
  cases head : first s.rows with
  | none => simp [head] at spec; simp [spec] at fired
  | some r =>
    simp only [head] at spec
    split at spec
    · rename_i ok
      have mark := bounded r (first_min head).1
      have gone : absent (without s key) key gen := by
        refine ⟨ok.2.1 ▸ mark, ?_⟩
        intro row mem same
        have excluded := (List.mem_filter.mp mem).2
        simp [same] at excluded
      simpa [spec] using silent (absent_run gone cmds) later
    · simp [spec] at fired

private theorem roundtrip (s : Timers) : restore (save s) = s := by
  cases s with
  | mk high rows =>
    simp [save, restore, List.map_map, Function.comp_def]

theorem restart_trace : restart := by
  intro s before after
  simp [roundtrip]

end NamedDeadlineProofs

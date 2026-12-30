import CheckpointContract

namespace CheckpointProofs
open CheckpointModel SourceCheckpoint

private theorem stopped (saved : UInt64) (xs : List Slot) :
    scanAll ⟨saved, true⟩ xs = ⟨saved, true⟩ := by
  induction xs with
  | nil => rfl
  | cons x xs ih => exact ih

private theorem frontier (saved : UInt64) (xs : List Slot) :
    scanAll ⟨saved, false⟩ xs =
      ⟨((xs.takeWhile ready).getLast?.map (·.occ.position)).getD saved, !(xs.all ready)⟩ := by
  induction xs generalizing saved with
  | nil => rfl
  | cons x xs ih =>
    change scanAll (scan _ x.occ.position (ready x)) xs = _
    cases h : ready x with
    | false => simp [scan, h, stopped]
    | true =>
      simp only [scan, h, List.takeWhile_cons, List.all_cons, Bool.true_and, ite_true,
        Bool.false_eq_true, ite_false, ih, List.getLast?_cons]
      cases (xs.takeWhile ready).getLast? <;> rfl

theorem maximum_prefix (saved : UInt64) (xs : List Slot) :
    let f := scanAll ⟨saved, false⟩ xs
    let last := (((xs.takeWhile ready).getLast?).map (·.occ.position)).getD saved
    choose saved f false = last ∧ choose saved f true = (if xs.all ready then last else saved) := by
  dsimp only
  rw [frontier]
  cases xs.all ready <;> exact ⟨rfl, rfl⟩

private theorem frame (s : State) (e : Event) :
    s.saved ≤ (step s e).saved ∧ (step s e).generation = s.generation ∧
      s.highWater ≤ (step s e).highWater := by
  cases e with
  | save whole result =>
    cases result <;> simp [step] <;> split <;> simp_all [consume, UInt64.le_of_lt]
  | submit row a =>
    simp [step]
    split
    · rename_i h
      exact ⟨UInt64.le_refl _, rfl, UInt64.le_of_lt h.2.1⟩
    · simp
  | readback p | restart p =>
    simp [step, resolve]
    split
    · rename_i h
      have le : s.saved ≤ p := h.elim (by rintro rfl; exact UInt64.le_refl _)
        (fun hh => UInt64.le_of_lt hh.1)
      simp [le, consume] <;> split <;> simp [le]
    · simp
  | _ => simp [step] <;> split <;> simp

theorem saved_monotone (s : State) (events : List Event) :
    s.saved ≤ (run s events).saved ∧ (run s events).generation = s.generation := by
  induction events generalizing s with
  | nil => exact ⟨UInt64.le_refl _, rfl⟩
  | cons e es ih =>
    obtain ⟨le, gen, _⟩ := frame s e
    obtain ⟨le', gen'⟩ := ih (step s e)
    exact ⟨UInt64.le_trans le le', gen'.trans gen⟩

theorem save_authority (s : State) (e : Event) :
    let p := (step s e).saved
    s.saved ≠ p →
      (∃ whole, e = .save whole .saved ∧ p = propose s whole) ∨
      (s.unknown = some p ∧ (e = .readback p ∨ e = .restart p)) := by
  cases e with
  | save whole result =>
    cases result <;> simp [step] <;> split <;> simp [consume]
  | readback p | restart p =>
    simp [step, resolve]
    split
    · rename_i h
      rcases h with eq | ⟨_, eq⟩
      · simp [eq]
      · simp [eq, consume] <;> split <;> simp
    · simp
  | _ => simp [step] <;> split <;> simp

theorem failed_save (s : State) (whole : Bool) : step s (.save whole .failed) = s := by
  simp [step]

theorem uncertain_save (s : State) (whole : Bool) :
    let p := propose s whole
    s.saved < p →
    let u := step s (.save whole .unknown)
    u.saved = s.saved ∧ u.unknown = some p ∧
    ∀ e, step u e ≠ u →
      ∃ pos, (pos = s.saved ∨ pos = p) ∧ (e = .readback pos ∨ e = .restart pos) := by
  intro p h
  have hu : step s (.save whole .unknown) = { s with unknown := some p } := by
    simp [step, show s.saved < propose s whole from h, p]
  rw [hu]
  refine ⟨rfl, rfl, ?_⟩
  intro e
  cases e with
  | readback x | restart x =>
    by_cases hx : s.saved = x ∨ p = x
    · intro _
      exact ⟨x, hx.imp Eq.symm Eq.symm, by simp⟩
    · simp only [not_or] at hx
      simp [step, resolve, hx.1, hx.2]
  | _ => simp [step, canSubmit, propose]

theorem ignore_receipt (s : State) (t : Token) (result : Receipt)
    (h : s.generation ≠ t.generation ∨ waiting t ∉ s.slots ∨ result = .timeout) :
    step s (.receipt t result) = s := by
  simp only [step]
  split
  · rename_i valid
    have absent := (h.resolve_left (not_not_intro valid.2.1)).resolve_right valid.2.2
    congr 1
    conv => rhs; rw [← List.map_id s.slots]
    apply List.map_congr_left
    intro x hx
    have ne : x ≠ waiting t := by rintro rfl; exact absent hx
    simp [ne]
  · rfl

theorem retire_failure (s : State) (t : Token) (hg : s.generation = t.generation)
    (hu : s.unknown = none) : waiting t ∉ (step s (.receipt t .failed)).slots := by
  simp [step, hg, hu]
  intro x _
  split <;> simp_all [waiting]


/-- Find the event that first made a state predicate true. -/
private theorem introduced (P : State → Prop) (s : State) (events : List Event)
    (absent : ¬P s) (present : P (run s events)) :
    ∃ before e after, events = before ++ [e] ++ after ∧
      ¬P (run s before) ∧ P (step (run s before) e) := by
  induction events generalizing s with
  | nil => exact False.elim (absent present)
  | cons e es ih =>
    by_cases h : P (step s e)
    · exact ⟨[], e, es, rfl, absent, h⟩
    · obtain ⟨pre, changed, post, eq, old, new⟩ := ih (step s e) h present
      exact ⟨e :: pre, changed, post, by rw [eq]; rfl, old, new⟩

private theorem new_target (s : State) (e : Event) (p : UInt64)
    (old : s.unknown ≠ some p) (new : (step s e).unknown = some p) :
    ∃ whole, e = .save whole .unknown ∧ p = propose s whole ∧ s.saved < p := by
  cases e with
  | save whole result =>
    cases result <;> simp [step, old] at new <;> split at new <;> simp_all [consume]
  | readback x | restart x =>
    simp only [step, resolve] at new
    repeat' first | split at new | solve | simp_all [consume]
  | _ => simp only [step] at new; split at new <;> exact False.elim (old new)

theorem proposed_before_loss (g start : UInt64) (events : List Event) (p : UInt64)
    (h : (run (initial g start) events).unknown = some p) :
    ∃ before whole after, events = before ++ [.save whole .unknown] ++ after ∧
      let s := run (initial g start) before
      p = propose s whole ∧ s.saved < p := by
  obtain ⟨before, e, after, eq, old, new⟩ :=
    introduced (fun s => s.unknown = some p) (initial g start) events (by simp [initial]) h
  obtain ⟨whole, rfl, hp⟩ := new_target _ _ _ old new
  exact ⟨before, whole, after, eq, hp⟩

private theorem align_mem (old : List Slot) (rows : List Occurrence) (x : Slot)
    (hx : x ∈ align old rows) (used : x.status ≠ .idle) : x ∈ old := by
  have notFresh (ys : List Occurrence) : x ∉ ys.map fresh := by
    intro h
    obtain ⟨y, _, rfl⟩ := List.mem_map.mp h
    exact used rfl
  induction rows generalizing old with
  | nil => simpa [align] using hx
  | cons y ys ih =>
    cases old with
    | nil => exact False.elim (notFresh (y :: ys) hx)
    | cons z zs =>
      simp only [align] at hx
      split at hx
      · exact List.mem_cons.mpr ((List.mem_cons.mp hx).imp_right (ih zs))
      · exact False.elim (notFresh _ hx)

/-- New live evidence can enter the retained rows only through one
submission or an exact pending-ticket match. -/
private theorem origin (s : State) (e : Event) (x : Slot)
    (old : x ∉ s.slots) (new : x ∈ (step s e).slots)
    (used : x.status ≠ .idle) (live : x.status ≠ .failed) :
    (x.status = .pending ∧ e = .submit x.occ x.attempt ∧ s.highWater < x.attempt) ∨
    (x.status = .confirmed ∧ e = .receipt ⟨s.generation, x.occ, x.attempt⟩ .confirmed ∧
      s.unknown = none ∧ ⟨x.occ, x.attempt, .pending⟩ ∈ s.slots) := by
  cases e with
  | batch rows =>
    simp only [step] at new
    split at new
    · exact False.elim (old (align_mem _ _ _ new used))
    · exact False.elim (old new)
  | submit row a =>
    simp only [step] at new
    split at new
    · rename_i h
      obtain ⟨y, hy, eq⟩ := List.mem_map.mp new
      split at eq
      · subst x
        exact .inl ⟨rfl, rfl, h.2.1⟩
      · subst y
        exact False.elim (old hy)
    · exact False.elim (old new)
  | receipt t result =>
    simp only [step] at new
    split at new
    · rename_i h
      obtain ⟨y, hy, eq⟩ := List.mem_map.mp new
      split at eq
      · rename_i ht
        subst y x
        cases result with
        | confirmed => exact .inr ⟨rfl, by rw [h.2.1]; rfl, h.1, hy⟩
        | timeout => exact False.elim (h.2.2 rfl)
        | failed => exact False.elim (live rfl)
      · subst y
        exact False.elim (old hy)
    · exact False.elim (old new)
  | save _ result =>
    cases result <;> simp only [step] at new <;> split at new <;>
      first | exact False.elim (old new) | exact False.elim (old (List.mem_of_mem_drop new))
  | readback p | restart p =>
    simp only [step, resolve] at new
    repeat' first
      | split at new
      | exact False.elim (old new)
      | exact False.elim (old (List.mem_of_mem_drop new))
      | contradiction

private theorem submitted (s : State) (events : List Event) (t : Token)
    (old : waiting t ∉ s.slots) (pending : waiting t ∈ (run s events).slots) :
    .submit t.occ t.attempt ∈ events ∧ s.highWater < t.attempt := by
  obtain ⟨pre, e, post, eq, absent, arrived⟩ :=
    introduced (fun u => waiting t ∈ u.slots) s events old pending
  rcases origin _ _ _ absent arrived (by simp [waiting]) (by simp [waiting]) with
    ⟨_, rfl, fresh⟩ | ⟨bad, _⟩
  · have increasing (a : State) (xs : List Event) : a.highWater ≤ (run a xs).highWater := by
      induction xs generalizing a with
      | nil => exact UInt64.le_refl _
      | cons x xs ih => exact UInt64.le_trans (frame a x).2.2 (ih (step a x))
    exact ⟨by simp [eq, waiting], UInt64.lt_of_le_of_lt (increasing s pre) fresh⟩
  · contradiction

theorem stale_receipt (s : State) (t : Token)
    (old : t.attempt ≤ s.highWater) (absent : waiting t ∉ s.slots) (events : List Event) :
    let later := run s events
    step later (.receipt t .confirmed) = later := by
  apply ignore_receipt
  right; left
  intro pending
  exact UInt64.not_lt.mpr old (submitted s events t absent pending).2

private theorem supported (g start : UInt64) (events : List Event) (x : Slot)
    (present : x ∈ (run (initial g start) events).slots) (confirmed : x.status = .confirmed) :
    let t := Token.mk g x.occ x.attempt
    ∃ before after, events = before ++ [.receipt t .confirmed] ++ after ∧
      .submit x.occ x.attempt ∈ before ∧
      (run (initial g start) before).unknown = none ∧
      waiting t ∈ (run (initial g start) before).slots := by
  obtain ⟨pre, e, post, eq, absent, arrived⟩ :=
    introduced (fun s => x ∈ s.slots) (initial g start) events (by simp [initial]) present
  rcases origin _ _ _ absent arrived (by simp [confirmed]) (by simp [confirmed]) with
    ⟨bad, _⟩ | ⟨_, he, unlocked, pending⟩
  · simp [confirmed] at bad
  · rw [(saved_monotone (initial g start) pre).2] at he
    subst e
    refine ⟨pre, post, eq, ?_, unlocked, pending⟩
    exact (submitted (initial g start) pre ⟨g, x.occ, x.attempt⟩ (by simp [initial]) pending).1

private theorem prefix_ready (xs : List Slot) (x : Slot) (h : x ∈ xs.takeWhile ready) :
    x.status = .confirmed := by
  induction xs with
  | nil => contradiction
  | cons y ys ih =>
    rw [List.takeWhile_cons] at h
    split at h
    · rcases List.mem_cons.mp h with rfl | tail
      · simpa [ready] using ‹ready x = true›
      · exact ih tail
    · contradiction

theorem prefix_evidence (g start : UInt64) (events : List Event) (whole : Bool) :
    let s := run (initial g start) events
    propose s whole ≠ s.saved →
      ∃ pre last rest, batch s = pre ++ [last] ++ rest ∧
        propose s whole = last.occ.position ∧ (whole = true → rest = []) ∧
        ∀ x ∈ pre ++ [last],
          let t := Token.mk g x.occ x.attempt
          ∃ before after, events = before ++ [.receipt t .confirmed] ++ after ∧
            .submit x.occ x.attempt ∈ before ∧
            (run (initial g start) before).unknown = none ∧
            waiting t ∈ (run (initial g start) before).slots := by
  intro s advance
  have unlocked : s.unknown = none := by
    cases h : s.unknown with
    | none => rfl
    | some p => exact False.elim (advance (by simp [propose, h]))
  have endpoint : propose s whole =
      (((batch s).takeWhile ready).getLast?.map (·.occ.position)).getD s.saved ∧
      (whole = true → (batch s).all ready = true) := by
    cases whole with
    | false => simp [propose, unlocked, (maximum_prefix s.saved (batch s)).1]
    | true =>
      simp [propose, unlocked, (maximum_prefix s.saved (batch s)).2] at advance ⊢
      exact ⟨fun x hx bad => by simp [advance.1 x hx] at bad, advance.1⟩
  cases h : ((batch s).takeWhile ready).getLast? with
  | none => exact False.elim (advance (by rw [endpoint.1, h]; rfl))
  | some last =>
    obtain ⟨pre, eq⟩ := List.getLast?_eq_some_iff.mp h
    refine ⟨pre, last, (batch s).dropWhile ready, ?_, ?_, ?_, ?_⟩
    · rw [← eq, List.takeWhile_append_dropWhile]
    · rw [endpoint.1, h]; rfl
    · intro hw
      have all := endpoint.2 hw
      suffices ∀ xs : List Slot, xs.all ready = true → xs.dropWhile ready = [] from
        this _ all
      intro xs
      induction xs with
      | nil => simp
      | cons y ys ih =>
        simp only [List.all_cons, Bool.and_eq_true]
        rintro ⟨hy, tail⟩
        simp [hy, ih tail]
    · intro x hx
      rw [← eq] at hx
      exact supported g start events x (List.mem_of_mem_take ((List.takeWhile_sublist _).subset hx))
        (prefix_ready _ _ hx)

private theorem matching (pre old : List Slot) (rows : List Occurrence) :
    align (pre ++ old) (pre.map Slot.occ ++ rows) = pre ++ align old rows := by
  induction pre <;> simp_all [align]

theorem changed_suffix (pre : List Slot) (old : Slot) (rest : List Slot)
    (row : Occurrence) (rows : List Occurrence) (changed : old.occ ≠ row) :
    align (pre ++ old :: rest) (pre.map Slot.occ ++ row :: rows) =
      pre ++ (row :: rows).map (fun r => ⟨r, 0, .idle⟩) := by
  rw [matching]
  simp [align, changed, fresh]

private theorem bounds (saved : UInt64) (pre : List Slot) (last : Slot)
    (h : ordered saved ((pre ++ [last]).map Slot.occ)) :
    saved < last.occ.position ∧
      (pre ++ [last]).takeWhile (fun x => decide (x.occ.position ≤ last.occ.position)) =
        pre ++ [last] := by
  induction pre generalizing saved with
  | nil => simpa [ordered] using h
  | cons x xs ih =>
    simp only [List.cons_append, List.map_cons, ordered, Bool.and_eq_true, decide_eq_true_eq] at h
    obtain ⟨lt, eq⟩ := ih _ h.2
    exact ⟨UInt64.lt_trans h.1 lt, by simp [UInt64.le_of_lt lt, eq]⟩

theorem split_retry (s : State) (pre : List Slot) (last : Slot) (tail : List Slot) :
    let part := pre ++ [last]
    s.slots = part ++ tail → s.unknown = none →
    ordered s.saved (part.map Slot.occ) → part.all ready →
    let retry := step s (.batch (part.map Slot.occ))
    retry.slots = s.slots ∧ batch retry = part ∧
      let saved := step retry (.save true .saved)
      saved.saved = last.occ.position ∧ saved.slots = tail := by
  intro part slots known orderedRows confirmed retry
  have kept := matching part tail []
  rw [List.append_nil, align, ← slots] at kept
  have eq : retry = {s with active := part.length} := by
    simp [retry, step, known, orderedRows, kept]
  have window : batch retry = part := by
    rw [eq]; simp only [batch, slots, List.take_left]
  refine ⟨by rw [eq], window, ?_⟩
  have all : part.takeWhile ready = part := by
    suffices ∀ xs : List Slot, xs.all ready → xs.takeWhile ready = xs from this _ confirmed
    intro xs
    induction xs with
    | nil => simp
    | cons y ys ih =>
      simp only [List.all_cons, Bool.and_eq_true]
      rintro ⟨hy, tail⟩
      simp [hy, ih tail]
  have prop : propose retry true = last.occ.position := by
    have unlocked : retry.unknown = none := by rw [eq]; exact known
    simp only [propose, unlocked, Option.isSome_none, Bool.false_eq_true, ite_false,
      (maximum_prefix retry.saved part).2, window, confirmed, ite_true, all]
    simp [part]
  obtain ⟨lt, cut⟩ := bounds s.saved pre last orderedRows
  simp only [step, prop, consume, window]
  simp only [eq, lt, ite_true, slots, part, cut, List.drop_left, and_self]

open CheckpointContract

theorem stable_operation : stableKey := by
  intro a b t u
  simp [opKey]

private theorem observed (stream : String) (expected : Occurrence → Request)
    (log : List (Event × Option Record)) (t : Token)
    (h : Event.receipt t .confirmed ∈ log.map (reconcile stream expected)) :
    ∃ r, (.receipt t .confirmed, some r) ∈ log ∧ r.committed = true ∧
      r.key = opKey stream t ∧ r.request = expected t.occ := by
  obtain ⟨⟨e, record⟩, member, eq⟩ := List.mem_map.mp h
  cases e with
  | receipt u result =>
    cases result <;> try solve | simp [reconcile] at eq
    cases record with
    | none => simp [reconcile, confirms] at eq
    | some r =>
      simp only [reconcile] at eq
      split at eq
      · rename_i accepted
        cases eq
        simp only [confirms, Bool.and_eq_true, decide_eq_true_eq] at accepted
        exact ⟨r,member,accepted.1.1,accepted.1.2,accepted.2⟩
      · cases eq
  | _ => simp [reconcile] at eq

theorem saved_commands : committedPrefix := by
  intro stream expected g start log e events s p moved
  have origin : ∃ before whole, List.IsPrefix before events ∧
      p = propose (run (initial g start) before) whole ∧
      p ≠ (run (initial g start) before).saved := by
    rcases save_authority s e moved with ⟨whole,_,hp⟩ | ⟨u,_⟩
    · exact ⟨events,whole,List.prefix_refl _,hp,Ne.symm moved⟩
    · obtain ⟨before, whole, after, eq, hp, lt⟩ := proposed_before_loss g start events p u
      exact ⟨before,whole,⟨[.save whole .unknown] ++ after, by rw [eq,List.append_assoc]⟩,hp,fun h => UInt64.lt_irrefl _ (h ▸ lt)⟩
  obtain ⟨before,whole,sub,hp,ne⟩ := origin
  obtain ⟨pre,last,rest,eq,pos,_,all⟩ := prefix_evidence g start before whole (hp ▸ ne)
  refine ⟨before,pre,last,rest,sub,eq,hp.trans pos,?_⟩
  intro x hx
  obtain ⟨xs,ys,witness,_⟩ := all x hx
  apply observed stream expected log ⟨g,x.occ,x.attempt⟩
  exact sub.subset (by simp [witness])

theorem replay_command : commandReplay := by
  intro d q retries
  constructor
  · by_cases same : q.request = d.request <;> simp [submitCommand, same]
  · induction retries with
    | nil => rfl
    | cons a rest ih => exact ih

private theorem counters_step (s : CursorRow) (op : Statement) :
    s.epoch ≤ (writeRow s op).epoch ∧ s.cursor ≤ (writeRow s op).cursor ∧
    s.issued ≤ (writeRow s op).issued := by
  cases op with
  | claim => simp only [writeRow]; split <;> simp
  | update seen c =>
    cases c <;> simp only [writeRow] <;> split
    all_goals first | exact ⟨Nat.le_refl _, Nat.le_refl _, Nat.le_refl _⟩ | (split <;> simp <;> omega)

theorem cursor_monotone : durableCounters := by
  intro s xs
  induction xs generalizing s with
  | nil => exact ⟨Nat.le_refl _,Nat.le_refl _,Nat.le_refl _⟩
  | cons op rest ih =>
    obtain ⟨a,b,c⟩ := counters_step s op
    obtain ⟨d,e,f⟩ := ih (writeRow s op)
    exact ⟨Nat.le_trans a d, Nat.le_trans b e, Nat.le_trans c f⟩

theorem reject_old_owner : fencedUpdates := by
  intro s stale xs c older later
  have h : stale ≠ later := fun eq =>
    (Nat.ne_of_lt (Nat.lt_of_lt_of_le older (cursor_monotone s xs).1)) (congrArg CursorRow.epoch eq)
  simp [writeRow,h]

private theorem reserved (s seen : CursorRow) :
    writeRow s (.update seen .reserve) ≠ s →
    (writeRow s (.update seen .reserve)).issued = s.issued+1 := by
  simp only [writeRow]
  split
  · simp
  · split <;> simp

theorem fresh_attempt : uniqueTickets := by
  intro s a b xs first later second ok success
  have one : first.issued = s.issued+1 := reserved s a ok
  have keep : first.issued ≤ later.issued := (cursor_monotone first xs).2.2
  have two : second.issued = later.issued+1 := reserved later b success
  omega

theorem claim_settles_write : takeoverRead := by
  intro s c bound written observed fresh
  have older : s.epoch < fresh.epoch := by simp [fresh,writeRow,bound]
  have same : observed.cursor = written.cursor ∧ observed.issued = written.issued := by
    simp only [observed,writeRow]
    split <;> simp
  exact ⟨same.1,same.2,by simp [fresh,writeRow,bound],by simp [fresh,writeRow,bound],
    reject_old_owner fresh s [] c older⟩

theorem disabled_rejection : refusalBoundary := by
  constructor
  · intros; rfl
  · intro policy q s reason written
    cases written <;> cases h : authorized policy ⟨q, s, reason⟩ <;> simp [submitTerminal, h]

theorem handled_decision : handledBoundary := by
  intro policy q s target reply actions plan
  rfl

theorem replay_terminal : terminalReplay := by
  intro policy t retries a later
  have preserved : later = some t := by
    unfold later
    induction retries with
    | nil => rfl
    | cons x xs ih => exact ih
  refine ⟨preserved, ?_, ?_⟩
  · simp only [preserved, submitTerminal]
  · intro d s r committed
    rw [committed]
    intro impossible
    cases impossible

theorem withhold_evidence : withheldEvidence := by
  refine ⟨?_, ?_, ?_⟩
  · intros; rfl
  · intro policy q s written
    cases written <;> rfl
  · intro policy ledger stream expected t
    constructor
    · rintro read (rfl | rfl | rfl) <;> rfl
    · intro read
      rfl

theorem saved_terminals : terminalPrefix := by
  intro policy ledger stream expected g start history e log events s p moved
  obtain ⟨before, pre, last, rest, sub, eq, pos, evidence⟩ :=
    saved_commands stream expected g start log e moved
  refine ⟨before, pre, last, rest, sub, eq, pos, ?_⟩
  intro x hx
  obtain ⟨r, member, accepted, key, request⟩ := evidence x hx
  change _ ∈ history.map (projectLookup policy ledger) at member
  obtain ⟨⟨event, read⟩, present, same⟩ := List.mem_map.mp member
  cases read with
  | verified op =>
    cases stored : ledger op with
    | none => simp [projectLookup, terminalRecord, stored] at same
    | some t =>
      simp [projectLookup, terminalRecord, stored] at same
      obtain ⟨rfl, rfl⟩ := same
      change op = (stream, g, x.occ) at key
      subst op
      refine ⟨present, ?_⟩
      cases t with
      | committed d after => exact .inl ⟨d, after, stored, request⟩
      | rejected refusal => exact .inr ⟨refusal, stored, request, accepted⟩
  | _ => simp [projectLookup, terminalRecord] at same

end CheckpointProofs

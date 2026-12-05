import LeanGoFsm.Core

namespace LeanGoFsm.Deferral

structure Command (E : Type) where
  id : Nat
  event : E
  deriving DecidableEq, Repr

structure Snapshot (S E : Type) where
  state : S
  lastID : Nat := 0
  pending : List (Command E) := []
  deriving DecidableEq, Repr

structure Delivery (E A : Type) where
  command : Command E
  actions : List A
  deriving DecidableEq, Repr

/-- One holding state (or composite) and the inputs it defers. -/
structure Policy (S E A : Type) where
  capacity : Nat
  holding : S → Bool
  deferrable : E → Bool
  step : S → E → S × List A

variable {S E A : Type} (p : Policy S E A)

structure Batch (S E A : Type) where
  state : S
  pending : List (Command E)
  deliveries : List (Delivery E A)

/-- Replay the oldest pending commands until the queue is empty or the machine
re-enters the holding state. The untouched suffix keeps its original IDs. -/
def release (s : S) : List (Command E) → Batch S E A
  | [] => ⟨s, [], []⟩
  | c :: cs =>
    if p.holding s then ⟨s, c :: cs, []⟩ else
      let (next, actions) := p.step s c.event
      let rest := release next cs
      ⟨rest.state, rest.pending, ⟨c, actions⟩ :: rest.deliveries⟩

/-- Even when another input steps the machine, staying in the holding state
preserves every queued command and emits no deliveries for them. -/
theorem release_while_holding (s : S) (hs : p.holding s = true) (q : List (Command E)) :
    release p s q = ⟨s, q, []⟩ := by
  cases q <;> simp [release, hs]

theorem release_fifo (s : S) (q : List (Command E)) :
    (release p s q).deliveries.map Delivery.command ++ (release p s q).pending = q := by
  induction q generalizing s with
  | nil => rfl
  | cons c cs ih => cases h : p.holding s <;> simp [release, h, ih]

/-- A rejected admission leaves the caller's snapshot intact. Accepted IDs start at one. -/
def dispatch (s : Snapshot S E) (e : E) : Option (Snapshot S E × List (Delivery E A)) :=
  let c : Command E := ⟨s.lastID + 1, e⟩
  if p.holding s.state && p.deferrable e then
    if s.pending.length < p.capacity then
      some (⟨s.state, c.id, s.pending ++ [c]⟩, [])
    else none
  else
    let (next, actions) := p.step s.state e
    let rest := release p next s.pending
    some (⟨rest.state, c.id, rest.pending⟩, ⟨c, actions⟩ :: rest.deliveries)

/-- Deferral never runs the command or emits effects. Overflow consumes no ID. -/
theorem defer_or_reject (s : Snapshot S E) (e : E)
    (hs : p.holding s.state = true) (he : p.deferrable e = true) :
    dispatch p s e = if s.pending.length < p.capacity then
      some (⟨s.state, s.lastID + 1, s.pending ++ [⟨s.lastID + 1, e⟩]⟩, []) else none := by
  simp [dispatch, hs, he]

/-- Successful and rejected inputs in any finite execution from an empty queue.
The delivery log is proof data and need not be persisted by a Go client. -/
inductive Execution (p : Policy S E A) : Snapshot S E → List (Delivery E A) → Prop where
  | start (s : S) : Execution p ⟨s, 0, []⟩ []
  | accepted (h : Execution p s log) (ok : dispatch p s e = some (next, ds)) :
      Execution p next (log ++ ds)
  | rejected (h : Execution p s log) (full : dispatch p s e = none) : Execution p s log

private theorem admission {s next : Snapshot S E} {e : E} {ds : List (Delivery E A)}
    (ok : dispatch p s e = some (next, ds)) (bound : s.pending.length ≤ p.capacity) :
    next.lastID = s.lastID + 1 ∧ next.pending.length ≤ p.capacity ∧
    (ds.map Delivery.command ++ next.pending).Perm (s.pending ++ [⟨next.lastID, e⟩]) ∧
    next.pending.Sublist (s.pending ++ [⟨next.lastID, e⟩]) := by
  unfold dispatch at ok
  split at ok
  · split at ok
    · cases ok
      exact ⟨rfl, by simp; omega, .refl _, .refl _⟩
    · contradiction
  · cases ok
    have fifo := release_fifo p (p.step s.state e).1 s.pending
    refine ⟨rfl, ?_, ?_, ?_⟩
    · have sizes := congrArg List.length fifo
      simp only [List.length_append, List.length_map] at sizes
      change (release p (p.step s.state e).1 s.pending).pending.length ≤ p.capacity
      omega
    · simp only [List.map_cons, List.cons_append]
      rw [fifo]
      exact List.perm_append_comm (l₁ := [_]) (l₂ := s.pending)
    · apply List.Sublist.trans _ (List.sublist_append_left s.pending _)
      have suffix := List.sublist_append_right ((release p (p.step s.state e).1 s.pending).deliveries.map Delivery.command)
        (release p (p.step s.state e).1 s.pending).pending
      rwa [fifo] at suffix

theorem Execution.accounted {s : Snapshot S E} {log : List (Delivery E A)}
    (h : Execution p s log) :
    s.pending.length ≤ p.capacity ∧
    ((log.map (fun d => d.command.id)) ++ s.pending.map Command.id).Perm (List.range' 1 s.lastID) ∧
    (s.pending.map Command.id).Sublist (List.range' 1 s.lastID) := by
  induction h with
  | start => exact ⟨Nat.zero_le _, .refl _, .refl _⟩
  | rejected _ _ ih => exact ih
  | accepted _ ok ih =>
    rename_i prev history event next deliveries _
    obtain ⟨fresh, bound, parts, queue⟩ := admission p ok ih.1
    refine ⟨bound, ?_, ?_⟩
    · have reordered := (parts.map Command.id).append_left (history.map (fun d => d.command.id))
      simp only [List.map_append, List.map_map, List.map_cons, List.map_nil, Function.comp_def] at reordered
      rw [List.map_append, List.append_assoc]
      apply reordered.trans
      rw [← List.append_assoc, fresh, List.range'_concat]
      simpa [Nat.add_comm] using ih.2.1.append_right [_]
    · have sub := queue.map Command.id
      simp only [List.map_append, List.map_cons, List.map_nil] at sub
      apply sub.trans
      rw [fresh, List.range'_concat]
      simpa [Nat.add_comm] using ih.2.2.append_right [prev.lastID + 1]

/-- Every released batch from a reachable queue has strictly increasing admission IDs. -/
theorem Execution.release_in_order {s : Snapshot S E} {log : List (Delivery E A)}
    (h : Execution p s log) (next : S) :
    ((release p next s.pending).deliveries.map (fun d => d.command.id)).Pairwise (· < ·) := by
  have fifo := congrArg (List.map Command.id) (release_fifo p next s.pending)
  simp only [List.map_append, List.map_map, Function.comp_def] at fifo
  have sub := (List.sublist_append_left _ _).trans (fifo ▸ (h.accounted p).2.2)
  exact List.Pairwise.sublist sub List.pairwise_lt_range'

/-- Each admitted ID occurs in exactly one pending command or delivery.
An unissued ID occurs in neither. -/
theorem Execution.exactly_once {s : Snapshot S E} {log : List (Delivery E A)}
    (h : Execution p s log) (id : Nat) :
    (log.map (fun d => d.command.id)).count id + (s.pending.map Command.id).count id =
      if 0 < id ∧ id ≤ s.lastID then 1 else 0 := by
  rw [← List.count_append, (h.accounted p).2.1.count_eq, List.count_range_1']
  split <;> split <;> first | rfl | omega

end LeanGoFsm.Deferral

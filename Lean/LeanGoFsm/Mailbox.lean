import LeanGoFsm.Core

namespace LeanGoFsm.Mailbox

/-- The caller observes the committed state and this command's actions. -/
structure Reply (S E A : Type) where
  event : E
  saved : Bool
  state : S
  actions : List A

def Reply.committedEvent (r : Reply S E A) : Option E :=
  if r.saved then some r.event else none

/-- A finite execution prefix, indexed by all admissions, the pending queue,
the published state, and the replies in processing order. -/
inductive Execution (step : S → E → S × List A) (initial : S) :
    List E → List E → S → List (Reply S E A) → Prop where
  | start : Execution step initial [] [] initial []
  | admit (h : Execution step initial admitted pending s replies) (e : E) :
      Execution step initial (admitted ++ [e]) (pending ++ [e]) s replies
  | saved (h : Execution step initial admitted (e :: pending) s replies) :
      Execution step initial admitted pending (step s e).1
        (replies ++ [⟨e, true, (step s e).1, (step s e).2⟩])
  | failed (h : Execution step initial admitted (e :: pending) s replies) :
      Execution step initial admitted pending s (replies ++ [⟨e, false, s, []⟩])

/-- Every processed prefix consumes admissions FIFO. Its published state and
concatenated reply actions agree with serial replay of exactly the successful saves. -/
theorem serial_prefix [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A)
    {initial s : S} {admitted pending : List E} {replies : List (Reply S E A)}
    (h : Execution m.step initial admitted pending s replies) :
    replies.map Reply.event ++ pending = admitted ∧
      (s, replies.flatMap Reply.actions) = m.runFrom initial (replies.filterMap Reply.committedEvent) := by
  induction h with
  | start => exact ⟨rfl, rfl⟩
  | admit h e ih => exact ⟨by simp [← ih.1], ih.2⟩
  | saved h ih =>
    refine ⟨by simpa [List.append_assoc] using ih.1, ?_⟩
    simp [Reply.committedEvent, m.runFrom_append, Machine.runFrom, ← ih.2]
  | failed h ih =>
    refine ⟨by simpa [List.append_assoc] using ih.1, ?_⟩
    simpa [Reply.committedEvent] using ih.2

/-! ### Closing on a committed terminal state -/

/-- `closed` marks a command that was admitted after the mailbox closed. -/
inductive Outcome where
  | committed | failed | closed
  deriving DecidableEq, Repr

/-- A receipt with a terminal outcome. `terminal` tells the caller that the
mailbox is closed after this command and that it should stop submitting. -/
structure Receipt (S A : Type) where
  outcome : Outcome
  state : S
  actions : List A
  terminal : Bool

/-- Drain admitted commands in FIFO order. Each command carries the result its
save would report if it were attempted. Once a save succeeds into a `final`
state, every later command gets a closed receipt with that state and no
actions, and its save is never attempted. A restored mailbox starts closed
exactly when its state is final. -/
def drain (step : S → E → S × List A) (final : S → Bool) : Bool → S → List (E × Bool) → List (Receipt S A)
  | _, _, [] => []
  | true, s, _ :: rest => ⟨.closed, s, [], true⟩ :: drain step final true s rest
  | false, s, (e, saved) :: rest =>
    if saved then
      ⟨.committed, (step s e).1, (step s e).2, final (step s e).1⟩ ::
        drain step final (final (step s e).1) (step s e).1 rest
    else ⟨.failed, s, [], false⟩ :: drain step final false s rest

/-- The state an open mailbox publishes after the given commands. -/
def openState (step : S → E → S × List A) : S → List (E × Bool) → S
  | s, [] => s
  | s, (e, true) :: rest => openState step (step s e).1 rest
  | s, (_, false) :: rest => openState step s rest

/-- No successful save among the commands reaches a final state. -/
def OpenThrough (step : S → E → S × List A) (final : S → Bool) : S → List (E × Bool) → Prop
  | _, [] => True
  | s, (e, true) :: rest => final (step s e).1 = false ∧ OpenThrough step final (step s e).1 rest
  | s, (_, false) :: rest => OpenThrough step final s rest

/-- A closed mailbox answers every later command with its final state, no
actions and a terminal receipt. -/
theorem closed_drain (step : S → E → S × List A) (final : S → Bool) (s : S) (cmds : List (E × Bool)) :
    drain step final true s cmds = cmds.map fun _ => ⟨.closed, s, [], true⟩ := by
  induction cmds with
  | nil => rfl
  | cons c rest ih => simp [drain, ih]

/-- Before the first committed final state, every receipt is open and not closed. -/
theorem open_prefix (step : S → E → S × List A) (final : S → Bool) (s : S) (pre : List (E × Bool))
    (h : OpenThrough step final s pre) :
    ∀ r ∈ drain step final false s pre, r.terminal = false ∧ r.outcome ≠ .closed := by
  induction pre generalizing s with
  | nil => simp [drain]
  | cons c rest ih =>
    obtain ⟨e, saved⟩ := c
    cases saved
    · intro r hr
      simp only [drain, Bool.false_eq_true, ↓reduceIte, List.mem_cons] at hr
      rcases hr with rfl | hr
      · simp
      · exact ih s h r hr
    · obtain ⟨notFinal, later⟩ := h
      intro r hr
      simp only [drain, ↓reduceIte, notFinal, List.mem_cons] at hr
      rcases hr with rfl | hr
      · simp
      · exact ih _ later r hr

/-- Receipts split at the first successfully committed final state. The
committing command gets the final state, its own actions and a terminal flag.
Every later command gets a closed receipt with that state and no actions. -/
theorem first_terminal_partition (step : S → E → S × List A) (final : S → Bool) (s : S)
    (pre : List (E × Bool)) (e : E) (post : List (E × Bool))
    (h : OpenThrough step final s pre) (closes : final (step (openState step s pre) e).1 = true) :
    drain step final false s (pre ++ (e, true) :: post) =
      drain step final false s pre ++
        (⟨.committed, (step (openState step s pre) e).1, (step (openState step s pre) e).2, true⟩ ::
          post.map fun _ => ⟨.closed, (step (openState step s pre) e).1, [], true⟩) := by
  induction pre generalizing s with
  | nil =>
    simp only [openState] at closes
    simp [drain, closes, closed_drain, openState]
  | cons c rest ih =>
    obtain ⟨e', saved⟩ := c
    cases saved
    · simpa [drain, openState] using ih s h closes
    · obtain ⟨notFinal, later⟩ := h
      simpa [drain, openState, notFinal] using ih _ later closes

/-- A failed save of a command that would reach a final state leaves the
mailbox open. The next command is dispatched from the unchanged state. -/
theorem failed_final_stays_open (step : S → E → S × List A) (final : S → Bool) (s : S) (e : E)
    (rest : List (E × Bool)) :
    drain step final false s ((e, false) :: rest) =
      ⟨.failed, s, [], false⟩ :: drain step final false s rest := rfl

end LeanGoFsm.Mailbox

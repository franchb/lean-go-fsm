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

end LeanGoFsm.Mailbox

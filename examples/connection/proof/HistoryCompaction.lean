import WorkflowHistoryProofs

namespace HistoryCompaction

open WorkflowHistory

namespace Contract

/-- Any successfully checked prefix may be replaced by its snapshot.
Even a divergent suffix produces the same replay outcome. -/
def checkedPrefix : Prop := ∀ step start earlier later checkpoint,
  replay step start earlier = some checkpoint →
  replay step checkpoint later = replay step start (earlier ++ later)

/-- A later suffix cannot hide a divergent prefix. -/
def failure : Prop := ∀ step start earlier later,
  replay step start earlier = none →
  replay step start (earlier ++ later) = none

/-- Checkpointing at any cut of a deterministic trace preserves its final state. -/
def suffix : Prop := ∀ step start earlier later,
  let checkpoint := dispatch step start earlier
  replay step checkpoint (record step checkpoint later) =
    replay step start (record step start (earlier ++ later))
end Contract

end HistoryCompaction

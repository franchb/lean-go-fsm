import HistoryCompaction

namespace HistoryCompaction.Proofs

open WorkflowHistory

private theorem splitReplay (step : Step) (start : String) (a b : History) :
    replay step start (a ++ b) = (replay step start a).bind (fun s => replay step s b) := by
  induction a generalizing start with
  | nil => rfl
  | cons e rest ih =>
    rcases e with ⟨cmd, d⟩
    simp only [List.cons_append, replay]
    split
    · exact ih _
    · rfl

theorem checkedPrefix : Contract.checkedPrefix := by
  intro step start a b checkpoint h
  rw [splitReplay, h]
  rfl

theorem failure : Contract.failure := by
  intro step start a b h
  rw [splitReplay, h]
  rfl

theorem suffix : Contract.suffix := by
  intro step start earlier later
  dsimp only
  rw [WorkflowHistory.Proofs.reconstruction, WorkflowHistory.Proofs.reconstruction]
  simp [dispatch, List.foldl_append]

end HistoryCompaction.Proofs

import UploadReplies
import UploadProofs

namespace UploadReplies.Proofs

theorem permitted : Contract.permitted := by
  intro s d i
  simp [response, (UploadProofs.explanation_erases s d i).1]
  exact (UploadProofs.exact_rejection s d i _).mp rfl

private theorem retained (db : Ledger) k r xs (h : db k = some r) :
    run db xs k = some r := by
  induction xs generalizing db with
  | nil => exact h
  | cons op xs ih =>
    rcases op with ⟨key,i,c,b⟩
    apply ih
    by_cases eq : k = key
    · subst key
      rcases r with ⟨_,_⟩
      simp [record, h]
    · unfold record
      split
      · exact h
      · cases b <;> simp [eq,h]

theorem stable : Contract.stable := by
  intro db key i r ops fresh
  have h := retained (record db key i r true).1 key (i,r) ops (by simp [record,fresh])
  dsimp only
  intro candidate
  constructor
  · rw [record, h]; simp
  · intro other ne
    rw [record, h]; simp [ne]

theorem failed : Contract.failed := by
  intro db key input reply fresh
  refine ⟨by simp [record, fresh], by simp [record, fresh], ?_⟩
  intro other ne
  simp [record, fresh, ne]

end UploadReplies.Proofs

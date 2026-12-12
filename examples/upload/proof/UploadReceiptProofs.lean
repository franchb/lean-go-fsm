import UploadReceipts
import UploadProofs

namespace UploadReceipts.Proofs

theorem fresh_dispatch : Contract.fresh := by
  intro s id i h
  simp [apply, h, (UploadProofs.explanation_erases s.state s.data i).1,
    (UploadProofs.explanation_erases s.state s.data i).2]
  exact UploadProofs.exact_rejection s.state s.data i

private theorem retained (s : Store) (id : String) (r : Receipt) (xs)
    (h : s.receipts id = some r) : (run s xs).receipts id = some r := by
  induction xs generalizing s with
  | nil => exact h
  | cons pair xs ih =>
    rcases pair with ⟨k,i⟩
    apply ih
    by_cases e : id = k
    · subst k; simp [apply, h]
    · unfold apply; split <;> simp [h, e]

theorem stable_retry : Contract.stable := by
  intro s id i later h
  let r : Receipt := ⟨i, s.version + 1, Upload.rejectionReason s.state s.data i⟩
  have keep := retained (apply s id i).1 id r later (by simp [apply, h, r, Upload.explainInput])
  dsimp only
  constructor
  · rw [apply, keep]; simp [r]
  · intro other ne
    rw [apply, keep]; simp [r, Ne.symm ne]

end UploadReceipts.Proofs

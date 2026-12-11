import CommandReceiptContract

namespace CommandReceiptProofs
open CommandReceipts

theorem atomic_commit : CommandReceiptContract.atomicCommit := by
  intro step db r fresh current
  simp [submit, publish, fresh, current]

private theorem preserves_receipt (step : Step) (db : Store) (r : Request) (saveOK : Bool)
    (h : db.receipt i c = some saved) : (submit step db r saveOK).1.receipt i c = some saved := by
  cases prior : db.receipt r.owner r.id with
  | some entry =>
    obtain ⟨input, version⟩ := entry
    simp [submit, prior, h]
  | none =>
    by_cases same : i = r.owner ∧ c = r.id
    · obtain ⟨rfl, rfl⟩ := same
      simp [prior] at h
    · by_cases current : (db.snapshot r.owner).1 = r.expected <;> cases saveOK <;>
        simp [submit, prior, current, publish, same, h]

theorem identical_retry : CommandReceiptContract.retry := by
  intro step db r v prior later saveOK
  have kept : (run step db later).receipt r.owner r.id = some (r.input, v) := by
    induction later generalizing db with
    | nil => exact prior
    | cons head rest ih => exact ih _ (preserves_receipt step db head.1 head.2 prior)
  simp [submit, kept]

theorem different_input : CommandReceiptContract.collision := by
  intro step db r input v prior differs saveOK
  simp [submit, prior, differs]

private theorem other_owner (step : Step) (db : Store) (r : Request) (saveOK : Bool)
    (other : i ≠ r.owner) (c : String) :
    let saved := (submit step db r saveOK).1
    saved.snapshot i = db.snapshot i ∧ saved.receipt i c = db.receipt i c := by
  cases prior : db.receipt r.owner r.id with
  | some entry =>
    obtain ⟨input, version⟩ := entry
    simp [submit, prior]
  | none =>
    by_cases current : (db.snapshot r.owner).1 = r.expected <;> cases saveOK <;>
      simp [submit, prior, current, publish, other]

theorem another_instance : CommandReceiptContract.independent := by
  intro step db a b different _ fresh current saveOK
  obtain ⟨state, receipt⟩ := other_owner step db a saveOK (Ne.symm different) b.id
  generalize (submit step db a saveOK).1 = first at *
  simp [submit, receipt, fresh, state, current, publish, different]

theorem failed_save : CommandReceiptContract.failedRetryable := by
  intro step db r fresh current
  simp [submit, fresh, current]

end CommandReceiptProofs

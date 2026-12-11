import ReasonComparison

namespace ReasonProofs
open LeanGoFsm.Migration ReasonComparison

theorem compatible : ReasonComparison.compatible := by
  refine ⟨⟨fun _ _ => rfl, ?_⟩, ?_⟩
  · rintro o _ rfl i
    exact ⟨rfl, rfl⟩
  · rintro ⟨s, d⟩ _ rfl i
    by_cases h : Upload.enabled s (Upload.eventKind i) = true
    · cases i with
      | Sent t | Resume t =>
        by_cases age : d.attempt < t <;>
          simp only [Upload.eventKind] at h <;> simp [*, oldReason, newReason, Upload.explainInput, BaselineReasons.explainInput, BaselineReasons.rejectionReason,
            Upload.rejectionReason, BaselineReasons.eventKind, Upload.eventKind, oldID, newID]
      | Ack p t =>
        by_cases part : d.part = p <;> by_cases same : d.attempt = t <;> by_cases stale : t < d.attempt <;>
          simp only [Upload.eventKind] at h <;> simp [*, oldReason, newReason, Upload.explainInput, BaselineReasons.explainInput, BaselineReasons.rejectionReason,
            Upload.rejectionReason, BaselineReasons.eventKind, Upload.eventKind, oldID, newID]
      | Timeout t =>
        by_cases same : d.attempt = t <;>
          simp only [Upload.eventKind] at h <;> simp [*, oldReason, newReason, Upload.explainInput, BaselineReasons.explainInput, BaselineReasons.rejectionReason,
            Upload.rejectionReason, BaselineReasons.eventKind, Upload.eventKind, oldID, newID]
      | _ =>
        simp only [Upload.eventKind] at h <;> simp [*, oldReason, newReason, Upload.explainInput, BaselineReasons.explainInput, BaselineReasons.rejectionReason,
          Upload.rejectionReason, BaselineReasons.eventKind, Upload.eventKind, oldID, newID]
    · cases i <;>
        simp only [Upload.eventKind] at h <;> simp [*, oldReason, newReason, Upload.explainInput, BaselineReasons.explainInput, BaselineReasons.rejectionReason,
          Upload.rejectionReason, BaselineReasons.eventKind, Upload.eventKind, oldID, newID]

theorem continuations : ReasonComparison.continuations := by
  intro s inputs
  exact Prod.ext (compatible.after_restore s trivial inputs).1
    (compatible.after_restore s trivial inputs).2

end ReasonProofs

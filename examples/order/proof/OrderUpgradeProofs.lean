import OrderUpgrade

namespace OrderUpgrade.Proofs

private theorem roundtrip (s : Live) : restore (upgrade s) = s := rfl

theorem all_schedules : Contract.continuation := by
  intro s ops
  induction ops generalizing s with
  | nil => exact roundtrip s
  | cons op ops ih => simp only [resume, roundtrip, ih, List.foldl_cons]

theorem deadline_head : Contract.firstDue := by
  intro s t ts now h due
  simp [all_schedules s [.expire t now], advance, h, due]

end OrderUpgrade.Proofs

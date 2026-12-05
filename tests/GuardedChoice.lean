import LeanGoFsm.GuardedChoice

namespace TestGuardedChoice

-- Both guards match 70. Reversing their order reverses the decision.
guarded_choice prioritizeReview (score : UInt8) : Nat where
  ordered over [69, 70, 71, 255]
  | review if score ≤ 70 => 1
  | approve if score ≥ 70 => 2

guarded_choice prioritizeApproval (score : UInt8) : Nat where
  ordered over [69, 70, 71, 255]
  | approve if score ≥ 70 => 2
  | review if score ≤ 70 => 1

example : prioritizeReview 70 0 = 1 ∧ prioritizeApproval 70 0 = 2 := by decide +kernel

-- A fallback covers only inputs without a matching guard.
guarded_choice withFallback (score : UInt8) : Nat where
  exclusive over [69, 70, 71]
  | low if score < 70 => 1
  | high if score > 70 => 2
  | _ => 3

example : [withFallback 69 0, withFallback 70 0, withFallback 71 0] =
    [1, 3, 2] := by decide +kernel

/-- error: guarded choice overlap at score=70 (low, high) -/
#guard_msgs in
guarded_choice ambiguous (score : UInt8) : Nat where
  exclusive over [69, 70, 71]
  | low if score ≤ 70 => 1
  | high if score ≥ 70 => 1
  | _ => 2

-- The caller's out-of-domain result never fills an in-domain gap.
guarded_choice oneInput (score : Nat) : Nat where
  exclusive over [70]
  | boundary if score == 70 => 1

example : oneInput 70 9 = 1 ∧ oneInput 69 9 = 9 := by decide +kernel

/-- error: guarded choice gap at score=71 -/
#guard_msgs in
guarded_choice uncovered (score : Nat) : Nat where
  ordered over [71, 70, 69]
  | low if score < 70 => 1

end TestGuardedChoice

import Approval

namespace ApprovalContract
open Approval LeanGoFsm.GuardedChoice

/-- Every Go byte belongs to the checked domain. Each has one matching guard. -/
def exclusiveApproval : Prop := ∀ score : UInt8,
  (firstMatch decision.rows decision.fallback score).isSome = true ∧
  decision.rows.Pairwise (fun a b => ¬ (a.guard score = true ∧ b.guard score = true))

def selectedBranch : Prop := ∀ score : UInt8,
  decision score .Ignore = (firstMatch decision.rows decision.fallback score).getD .Ignore

/-- Public branch, destination, and ordered output for every submission to Pending. -/
def publicDecision : Prop := ∀ (score : UInt8) (d : Data),
  let r := stepInput .Pending d ⟨score⟩
  (r.data.branch, r.state, r.actions.toList) =
    if score < 70 then (.Review, .InReview, [.QueueReview])
    else (.Approve, .Approved, [.ReleaseFunds])

end ApprovalContract

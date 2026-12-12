import UploadReceipts

namespace UploadReplies
open Upload

abbrev Key := String × String

structure Response where
  reason : RejectionReason
  expectedAttempt : UInt64
  next : State
  deriving DecidableEq

def response (s : State) (d : Data) (i : Input) : Response :=
  let r := explainInput s d i
  ⟨r.reason, d.attempt, r.result.state⟩

/-- The pure handler supplies the attempted reply. The ledger can only
install it once. Input identity includes all command arguments. -/
abbrev Ledger := Key → Option (Input × Response)

def record (db : Ledger) (key : Key) (input : Input) (reply : Response)
    (commit : Bool) : Ledger × Option Response :=
  match db key with
  | some (prior,r) => (db, if input = prior then some r else none)
  | none => if commit then
      (fun k => if k = key then some (input,reply) else db k, some reply)
    else (db, none)

def run (db : Ledger) : List (Key × Input × Response × Bool) → Ledger
  | [] => db
  | (k,i,r,c) :: xs => run (record db k i r c).1 xs

namespace Contract
def permitted : Prop := ∀ s d i,
  let r := response s d i
  r.next = (stepInput s d i).state ∧ r.expectedAttempt = d.attempt ∧
    UploadContract.reasonApplies s d i r.reason

def stable : Prop := ∀ db key input reply ops, db key = none →
  let after := run (record db key input reply true).1 ops
  ∀ candidate, record after key input candidate true = (after, some reply) ∧
    ∀ other, other ≠ input → record after key other candidate true = (after, none)

def failed : Prop := ∀ db key input reply, db key = none →
  record db key input reply false = (db, none) ∧
  (record db key input reply true).1 key = some (input, reply) ∧
  ∀ other, other ≠ key → (record db key input reply true).1 other = db other
end Contract
end UploadReplies

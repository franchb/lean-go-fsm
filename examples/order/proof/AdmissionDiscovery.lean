import DurableAdmission

namespace AdmissionDiscovery
open DurableAdmission

/-- The scan contains one row per instance in the database, in scan order. -/
structure Instance where
  owner : String
  mailbox : Mailbox

structure Selection where
  skipped : List Instance
  selected : Instance
  remaining : List Instance

def discover : List Instance → Option Selection
  | [] => none
  | row :: rows =>
    if row.mailbox.pending.isEmpty then
      (discover rows).map fun hit => {hit with skipped := row :: hit.skipped}
    else some ⟨[], row, rows⟩

/-- Apply the same per-instance transaction as named consumption at the selected row. -/
def advance (step : Dispatch) (rows : List Instance) (saveOK : Bool) : List Instance :=
  match discover rows with
  | none => rows
  | some hit =>
    let row := hit.selected
    hit.skipped ++ {row with mailbox := consume row.mailbox step saveOK} :: hit.remaining

def backlog : List Instance → Nat
  | [] => 0
  | row :: rows => row.mailbox.pending.length + backlog rows

def runWorker (step : Dispatch) (rows : List Instance) : Nat → List Instance
  | 0 => rows
  | n + 1 => runWorker step (advance step rows true) n

namespace Contract

/-- A scan of the incoming queues finds work exactly when some queue is nonempty. -/
def idle : Prop := ∀ rows, discover rows = none ↔ ∀ row ∈ rows, row.mailbox.pending = []

/-- Only the first ready row changes, by its ordinary head transaction. -/
def selectedHead : Prop := ∀ step rows hit, discover rows = some hit →
  ∃ command tail, hit.selected.mailbox.pending = command :: tail ∧
    rows = hit.skipped ++ hit.selected :: hit.remaining ∧
    (∀ row ∈ hit.skipped, row.mailbox.pending = []) ∧
    (consume hit.selected.mailbox step true).pending = tail ∧
    advance step rows true = hit.skipped ++
      {hit.selected with mailbox := consume hit.selected.mailbox step true} :: hit.remaining

/-- Every successful nonempty scan consumes exactly one input across the database. -/
def decreases : Prop := ∀ step rows hit, discover rows = some hit →
  backlog (advance step rows true) + 1 = backlog rows

/-- Failure leaves the complete store, including the selected command, intact. -/
def rollback : Prop := ∀ step rows, advance step rows false = rows

/-- In the absence of new admissions, a worker can drain a finite backlog. -/
def finiteDrain : Prop := ∀ step rows, discover (runWorker step rows (backlog rows)) = none

end Contract
end AdmissionDiscovery

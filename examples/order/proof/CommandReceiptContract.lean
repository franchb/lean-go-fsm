import CommandReceipts

namespace CommandReceiptContract
open CommandReceipts

def atomicCommit : Prop := ∀ step db r,
  db.receipt r.owner r.id = none → (db.snapshot r.owner).1 = r.expected →
  let (saved, outcome) := submit step db r true
  let version := r.expected + 1
  let (next, effects) := step (db.snapshot r.owner).2 r.input
  outcome = .committed version ∧ saved.snapshot r.owner = (version, next) ∧
  saved.receipt r.owner r.id = some (r.input, version) ∧
  saved.intents r.owner = db.intents r.owner ++ effects.map (version, ·)

/-- Even after later commands (including failed saves), an identical retry
returns its original version without changing any snapshot, receipt or intent. -/
def retry : Prop := ∀ step db r v,
  db.receipt r.owner r.id = some (r.input, v) → ∀ later saveOK,
  let saved := run step db later
  submit step saved r saveOK = (saved, .committed v)

def collision : Prop := ∀ step db r input v,
  db.receipt r.owner r.id = some (input, v) → input ≠ r.input → ∀ saveOK,
  submit step db r saveOK = (db, .reused)

/-- The same command ID may be freshly committed on a second instance. -/
def independent : Prop := ∀ step db a b, a.owner ≠ b.owner → a.id = b.id →
  db.receipt b.owner b.id = none → (db.snapshot b.owner).1 = b.expected → ∀ saveOK,
  let first := (submit step db a saveOK).1
  let (second, outcome) := submit step first b true
  outcome = .committed (b.expected + 1) ∧
  second.receipt b.owner b.id = some (b.input, b.expected + 1) ∧
  second.receipt a.owner a.id = first.receipt a.owner a.id ∧
  second.snapshot a.owner = first.snapshot a.owner ∧ second.intents a.owner = first.intents a.owner

def failedRetryable : Prop := ∀ step db r,
  db.receipt r.owner r.id = none → (db.snapshot r.owner).1 = r.expected →
  let (afterFailure, outcome) := submit step db r false
  afterFailure = db ∧ outcome = .failed ∧
  (submit step afterFailure r true).2 = .committed (r.expected + 1)

end CommandReceiptContract

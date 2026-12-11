namespace CommandReceipts

/-- Snapshots, inputs and effect payloads are opaque encodings. Each instance
has its own version and ordered sequence of persisted effect intents. -/
structure Store where
  snapshot : String → Nat × String
  receipt : String → String → Option (String × Nat)
  intents : String → List (Nat × String)

structure Request where
  owner : String
  id : String
  input : String
  expected : Nat
  idNonempty : id ≠ ""

abbrev Step := String → String → String × List String

inductive Outcome where
  | committed (version : Nat)
  | reused | stale | failed
  deriving DecidableEq

/-- Publish the snapshot, receipt and effects together. A receipt records the
version the caller can recover independently of subsequent transitions. -/
def publish (db : Store) (r : Request) (version : Nat) (state : String)
    (effects : List String) : Store where
  snapshot i := if i = r.owner then (version, state) else db.snapshot i
  receipt i c := if i = r.owner ∧ c = r.id then some (r.input, version) else db.receipt i c
  intents i := if i = r.owner then db.intents i ++ effects.map (version, ·) else db.intents i

def submit (step : Step) (db : Store) (r : Request) (saveOK : Bool) : Store × Outcome :=
  match db.receipt r.owner r.id with
  | some (input, version) =>
    (db, if input = r.input then .committed version else .reused)
  | none =>
    let old := db.snapshot r.owner
    if old.1 ≠ r.expected then (db, .stale)
    else if saveOK then
      let next := step old.2 r.input
      (publish db r (old.1 + 1) next.1 next.2, .committed (old.1 + 1))
    else (db, .failed)

def run (step : Step) (db : Store) : List (Request × Bool) → Store
  | [] => db
  | (r, saveOK) :: rest => run step (submit step db r saveOK).1 rest

end CommandReceipts

import Connection

namespace ConditionalCommand

structure Revision where
  version : Nat
  snapshot : String
  deriving DecidableEq

structure Command where
  id : String
  input : String

structure Run where
  current : Revision
  receipts : List (String × String × String)
  intents : List String

structure Decision where
  snapshot : String
  reply : String
  effects : List String

abbrev Step := String → String → Decision

/-- Under the run lock, an existing identity takes precedence over checking
the revision. The modeled token assumes exact snapshot equality. -/
def dispatch (r : Run) (rev : Revision) (c : Command) (step : Step) : Run × Option String :=
  match r.receipts.lookup c.id with
  | some (input, reply) => (r, if input = c.input then some reply else none)
  | none =>
    if r.current = rev then
      let d := step r.current.snapshot c.input
      (⟨⟨r.current.version+1,d.snapshot⟩, (c.id,c.input,d.reply) :: r.receipts,
        r.intents ++ d.effects⟩, some d.reply)
    else (r, none)

namespace Contract

/-- A stale token cannot change the snapshot, version, intents or ledger. -/
def stale : Prop := ∀ (r : Run) rev c step, r.current ≠ rev → (dispatch r rev c step).1 = r

/-- After a new command wins, every competing request on the old revision
leaves the winning result intact, including when the snapshot bytes did not change. -/
def exclusive : Prop := ∀ (r : Run) (c other : Command) first second,
  r.receipts.lookup c.id = none →
  let winner := (dispatch r r.current c first).1
  winner.current.version = r.current.version+1 ∧
  (dispatch winner r.current other second).1 = winner

/-- A matching retry recovers the original reply at any revision. -/
def idempotent : Prop := ∀ (r : Run) (c : Command) reply rev step,
  r.receipts.lookup c.id = some (c.input,reply) →
  dispatch r rev c step = (r,some reply)
end Contract

end ConditionalCommand

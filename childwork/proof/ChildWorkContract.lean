import ChildWork

namespace ChildWorkContract
open ChildWork

abbrev Session := State × Data

def observe (s : State) (d : Data) (i : Input) : Session × List Effect :=
  let r := stepInput s d i
  ((r.state, r.data), r.actions.toList.map (bindEffect s d i r.state r.data))

def report (success : Bool) (id : UInt64) : Input :=
  if success then .Success id else .Failure id

def terminal (success : Bool) : State := if success then .Succeeded else .Failed
def notify (success : Bool) : Action := if success then .ParentSucceeded else .ParentFailed

def freshEntry : Prop := ∀ s d,
  if s ≠ .Running ∧ d.attempt < 0xffffffffffffffff then
    enabledInput s d .Begin = true ∧ d.attempt < d.attempt + 1 ∧
    observe s d .Begin = ((.Running, ⟨d.attempt + 1, 0, 0⟩), [⟨.StartChild, d.attempt + 1⟩])
  else
    enabledInput s d .Begin = false ∧ observe s d .Begin = ((s, d), [])

def ownedReport : Prop := ∀ s d success id,
  if s = .Running ∧ id = d.attempt then
    enabledInput s d (report success id) = true ∧
    observe s d (report success id) =
      ((terminal success, d), [⟨.CancelChild, id⟩, ⟨notify success, id⟩])
  else
    enabledInput s d (report success id) = false ∧ observe s d (report success id) = ((s, d), [])

def cancelExit : Prop := ∀ d,
  observe .Running d .Cancel = ((.Idle, d), [⟨.CancelChild, d.attempt⟩])

/-- A released token can be the latest issued token while idle, or an older token. -/
def Retired (id : UInt64) (s : State) (d : Data) : Prop :=
  id < d.attempt ∨ (id = d.attempt ∧ s ≠ .Running)

def runFrom (s : State) (d : Data) : List Input → Session
  | [] => (s, d)
  | i :: rest => let r := stepInput s d i; runFrom r.state r.data rest

/-- Any exit retires its attempt. After every future finite input stream, a delayed
success or failure for a retired attempt is disabled and has no effects. -/
def exitRetires : Prop := ∀ d i, (stepInput .Running d i).state ≠ .Running →
  let (next, effects) := observe .Running d i
  Retired d.attempt next.1 next.2 ∧ effects.head? = some ⟨.CancelChild, d.attempt⟩

def retiredReportsSilent : Prop := ∀ id s d, Retired id s d → ∀ inputs success,
  let (next, after) := runFrom s d inputs
  enabledInput next after (report success id) = false ∧
    observe next after (report success id) = ((next, after), [])

/-- Identity is compared before dispatch. The Go owner string is opaque to the worker. -/
def progressInput (owner sender : String) (id seq units : UInt64) : Input :=
  .Progress (owner == sender) id seq units

def progressAgreement : Prop := ∀ (s : State) (d : Data) owner sender id seq units,
  let msg := progressInput owner sender id seq units
  if s = .Running ∧ owner = sender ∧ id = d.attempt ∧ d.sequence < seq then
    enabledInput s d msg = true ∧ observe s d msg = ((.Running, ⟨id, seq, units⟩), [])
  else enabledInput s d msg = false ∧ observe s d msg = ((s, d), [])

/-- Persistence records control, attempt and both progress fields. -/
structure Saved where
  control : State
  attempt : UInt64
  sequence : UInt64
  completed : UInt64

def save (s : Session) : Saved := ⟨s.1, s.2.attempt, s.2.sequence, s.2.completed⟩
def restore (b : Saved) : Session := (b.control, ⟨b.attempt, b.sequence, b.completed⟩)

def persistenceRoundTrip : Prop := ∀ s, restore (save s) = s

def progressAfterRestore : Prop := ∀ (s : State) (d : Data) (inputs : List Input) owner sender id seq units,
  let (control, data) := restore (save (runFrom s d inputs))
  let msg := progressInput owner sender id seq units
  observe control data msg =
    (if control = .Running ∧ owner = sender ∧ id = data.attempt ∧ data.sequence < seq
      then ((.Running, ⟨id, seq, units⟩), []) else ((control, data), []))

def retiredProgressSilent : Prop := ∀ id s d, Retired id s d → ∀ inputs owner sender seq units,
  let (control, data) := restore (save (runFrom s d inputs))
  observe control data (progressInput owner sender id seq units) = ((control, data), [])

/-- A request is addressed by instance and slot. Each high-water mark
survives retirement and is independent of the other slots. -/
abbrev Address := String × String
abbrev Pool := Address → Session

def updateSlot (slots : Pool) (k : Address) (i : Input) : Pool :=
  fun j => if j = k then (observe (slots k).1 (slots k).2 i).1 else slots j

def runSlots (slots : Pool) : List (Address × Input) → Pool
  | [] => slots
  | (k,i) :: xs => runSlots (updateSlot slots k i) xs

def liveTicket (s : Session) (id : UInt64) : Prop :=
  s.1 = .Running ∧ s.2.attempt = id

instance (s : Session) (id : UInt64) : Decidable (liveTicket s id) := by
  unfold liveTicket
  infer_instance

def retireTicket (slots : Pool) (k : Address) (id : UInt64) (cancel : Bool) : Bool × Pool :=
  if liveTicket (slots k) id then
    (true, updateSlot slots k (if cancel then .Cancel else .Success id))
  else (false, slots)

/-- Other slots are unaffected and only a live generation may be retired. -/
def slotIsolation : Prop :=
  (∀ slots k i j, j ≠ k → updateSlot slots k i j = slots j) ∧
  (∀ slots k id cancel, (retireTicket slots k id cancel).1 = true ↔ liveTicket (slots k) id)

/-- Once retired, neither a duplicate reply nor a delayed cancellation
can consume the replacement even after arbitrary interleaved operations. -/
def slotRetirement : Prop := ∀ slots k id cancel,
  (retireTicket slots k id cancel).1 = true → ∀ xs later,
    let after := runSlots (retireTicket slots k id cancel).2 xs
    retireTicket after k id later = (false, after)

end ChildWorkContract

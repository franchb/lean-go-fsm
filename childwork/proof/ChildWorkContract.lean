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
    observe s d .Begin = ((.Running, ⟨d.attempt + 1⟩), [⟨.StartChild, d.attempt + 1⟩])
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

end ChildWorkContract

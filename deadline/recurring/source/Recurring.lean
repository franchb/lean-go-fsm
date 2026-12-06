import LeanGoFsm.DSL

fsm Recurring where
  states [Inactive, Armed]
  events [Arm, Cancel, Expire, Exhausted, InvalidPeriod, Ignore]
  actions [Tick, Overflow, BadPeriod]
  initial Inactive
  transitions {
    Inactive on Arm => Armed emits [],
    Armed on Cancel => Inactive emits [],
    Armed on Expire => Armed emits [Tick],
    Inactive on InvalidPeriod => Inactive emits [BadPeriod],
    Inactive on Exhausted => Inactive emits [Overflow],
    Armed on Exhausted => Armed emits [Overflow]
  } default stay

namespace Recurring

structure Data where
  activation : UInt64
  due : UInt64
  period : UInt64
  deriving DecidableEq, Repr

inductive Input where
  | Enter (now period : UInt64)
  | Exit
  | Deliver (activation scheduled now : UInt64)
  deriving DecidableEq, Repr

structure InputResult where
  state : State
  data : Data
  actions : Actions

def limit : UInt64 := 0xffffffffffffffff

/-- Distance to the next point of the saved cadence, including a full period
when delivery lands exactly on a due tick. -/
def advanceBy (due period now : UInt64) := period - (now - due) % period

def result (s : State) (d : Data) (e : Event) : InputResult :=
  let r := stepResult s e
  ⟨r.state, d, r.actions⟩

def occurrenceDue (d : Data) (activation scheduled now : UInt64) : Bool :=
  if activation = d.activation then
    if scheduled = d.due then
      if d.due ≤ now then decide (0 < d.period) else false
    else false
  else false

def armed : State → Bool
  | .Armed => true
  | .Inactive => false

/-- Unsigned addition preserves its lower bound exactly when it fits. -/
def fitsTick (now distance : UInt64) : Bool := decide (now ≤ now + distance)

def canArm (d : Data) (now period : UInt64) : Bool :=
  if d.activation < limit then fitsTick now period else false

def enter (s : State) (d : Data) (now period : UInt64) : InputResult :=
  if armed s then result s d .Ignore
  else if period = 0 then result s d .InvalidPeriod
  else if canArm d now period then result s ⟨d.activation + 1, now + period, period⟩ .Arm
  else result s d .Exhausted

def eligible (s : State) (d : Data) (activation scheduled now : UInt64) : Bool :=
  if armed s then occurrenceDue d activation scheduled now else false

def advance (s : State) (d : Data) (now distance : UInt64) : InputResult :=
  if fitsTick now distance then result s {d with due := now + distance} .Expire
  else result s d .Exhausted

def deliver (s : State) (d : Data) (activation scheduled now : UInt64) : InputResult :=
  if eligible s d activation scheduled now then advance s d now (advanceBy d.due d.period now)
  else result s d .Ignore

def stepInput (s : State) (d : Data) : Input → InputResult
  | .Enter now period => enter s d now period
  | .Exit => result s ⟨d.activation, 0, 0⟩ .Cancel
  | .Deliver activation scheduled now => deliver s d activation scheduled now

end Recurring

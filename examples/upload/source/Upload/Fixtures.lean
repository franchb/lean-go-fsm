import Upload

namespace Upload.Fixtures
open Lean LeanGoFsm

inductive Class where
  | beginPart | freshSent | nonfreshSent | matchingAck | wrongPart | staleAck | futureAck
  | matchingTimeout | wrongTimeout | pause | freshResume | nonfreshResume | cancel | unavailable
  deriving DecidableEq, Repr

instance : Fintype Class where
  elems := [.beginPart, .freshSent, .nonfreshSent, .matchingAck, .wrongPart, .staleAck, .futureAck,
    .matchingTimeout, .wrongTimeout, .pause, .freshResume, .nonfreshResume, .cancel, .unavailable]
  complete c := by cases c <;> decide

def accepts : Class → Bool
  | .beginPart | .freshSent | .matchingAck | .matchingTimeout | .pause | .freshResume | .cancel => true
  | _ => false

private def eventKind : Input → Event
  | .Begin _ => .Begin | .Sent _ => .Sent | .Ack .. => .Ack | .Timeout _ => .Timeout
  | .Pause => .Pause | .Resume _ => .Resume | .Cancel => .Cancel

/-- Count a payload boundary only where the control state handles that kind of request. -/
def classifyCase (s : State) (d : Data) (i : Input) : Class :=
  if !enabled s (eventKind i) then .unavailable else
    match i with
    | .Begin _ => .beginPart
    | .Sent t => if d.attempt < t then .freshSent else .nonfreshSent
    | .Ack p t => if d.part ≠ p then .wrongPart else if d.attempt = t then .matchingAck
                  else if t < d.attempt then .staleAck else .futureAck
    | .Timeout t => if d.attempt = t then .matchingTimeout else .wrongTimeout
    | .Pause => .pause
    | .Resume t => if d.attempt < t then .freshResume else .nonfreshResume
    | .Cancel => .cancel

theorem guard_agreement (s : State) (d : Data) (i : Input) :
    accepts (classifyCase s d i) = enabledInput s d i := by
  have ignored : enabled s .Ignore = false := by cases s <;> rfl
  cases h : enabled s (eventKind i) <;> cases i with
  | Begin _ | Pause | Cancel =>
    simp only [eventKind] at h
    simp [classifyCase, enabledInput, classify, eventKind, h, accepts]
  | Sent t | Resume t =>
    simp only [eventKind] at h
    by_cases newer : d.attempt < t <;> simp [classifyCase, enabledInput, classify, eventKind, h, newer, ignored, accepts]
  | Timeout t =>
    simp only [eventKind] at h
    by_cases same : d.attempt = t <;> simp [classifyCase, enabledInput, classify, eventKind, h, same, ignored, accepts]
  | Ack p t =>
    simp only [eventKind] at h
    by_cases part : d.part = p <;> by_cases token : d.attempt = t <;> by_cases old : t < d.attempt <;>
      simp [classifyCase, enabledInput, classify, eventKind, h, part, token, old, ignored, accepts]

def initialData : Data := ⟨0, 0⟩

/-- Each case starts at initialState with initialData. Rejected inputs are ordinary steps. -/
def witnesses : List (List Input) := [
  [.Pause, .Begin 42, .Sent 0, .Sent 7, .Pause, .Resume 7, .Resume 8,
   .Ack 42 7, .Ack 41 8, .Ack 42 9, .Ack 42 8],
  [.Begin 42, .Sent 18446744073709551615, .Timeout 6, .Timeout 18446744073709551615, .Cancel]
]

local instance : ToJson UInt32 := ⟨fun n => toJson n.toNat⟩
local instance : FromJson UInt32 where
  fromJson? j := do
    let n ← j.getNat?
    if n < UInt32.size then return UInt32.ofNat n
    throw "part is outside the UInt32 range"

deriving instance ToJson, FromJson for Data
deriving instance ToJson, FromJson for Event

/-- Requests use the Go handler's JSON object with a decimal-string attempt ID. -/
instance : ToJson Input where
  toJson i := Json.mkObj <| [("command", toJson (eventKind i))] ++ (match i with
    | .Begin p => [("part", toJson p)]
    | .Sent t | .Resume t | .Timeout t => [("attempt", toJson t)]
    | .Ack p t => [("part", toJson p), ("attempt", toJson t)]
    | .Pause | .Cancel => [])

instance : FromJson Input where
  fromJson? j := do
    match ← j.getObjValAs? Event "command" with
    | .Begin => return .Begin (← j.getObjValAs? UInt32 "part")
    | .Sent => return .Sent (← j.getObjValAs? UInt64 "attempt")
    | .Ack => return .Ack (← j.getObjValAs? UInt32 "part") (← j.getObjValAs? UInt64 "attempt")
    | .Timeout => return .Timeout (← j.getObjValAs? UInt64 "attempt")
    | .Resume => return .Resume (← j.getObjValAs? UInt64 "attempt")
    | .Pause => return .Pause
    | .Cancel => return .Cancel
    | .Ignore => throw "Ignore is an internal event"

deriving instance ToJson, FromJson for Action
deriving instance DecidableEq, ToJson, FromJson for Effect

end Upload.Fixtures

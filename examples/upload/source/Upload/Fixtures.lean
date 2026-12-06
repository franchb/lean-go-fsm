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

/-- Refine accepted commands into fixture classes. Rejected commands use the
same reason as the generated Go API, keeping the v1 fixture names stable. -/
def classifyCase (s : State) (d : Data) (i : Input) : Class :=
  match rejectionReason s d i with
  | .Unavailable => .unavailable
  | .NonfreshSent => .nonfreshSent
  | .NonfreshResume => .nonfreshResume
  | .WrongPart => .wrongPart
  | .StaleAck => .staleAck
  | .FutureAck => .futureAck
  | .WrongTimeout => .wrongTimeout
  | .None => match i with
    | .Begin _ => .beginPart | .Sent _ => .freshSent | .Ack .. => .matchingAck
    | .Timeout _ => .matchingTimeout | .Pause => .pause | .Resume _ => .freshResume | .Cancel => .cancel

theorem guard_agreement (s : State) (d : Data) (i : Input) :
    accepts (classifyCase s d i) = enabledInput s d i := by
  have ignored : enabled s .Ignore = false := by cases s <;> rfl
  cases h : enabled s (eventKind i) <;> cases i with
  | Begin _ | Pause | Cancel =>
    simp only [eventKind] at h
    simp [classifyCase, rejectionReason, enabledInput, classify, eventKind, h, accepts]
  | Sent t | Resume t =>
    simp only [eventKind] at h
    by_cases newer : d.attempt < t <;> simp [classifyCase, rejectionReason, enabledInput, classify, eventKind, h, newer, ignored, accepts]
  | Timeout t =>
    simp only [eventKind] at h
    by_cases same : d.attempt = t <;> simp [classifyCase, rejectionReason, enabledInput, classify, eventKind, h, same, ignored, accepts]
  | Ack p t =>
    simp only [eventKind] at h
    by_cases part : d.part = p <;> by_cases token : d.attempt = t <;> by_cases old : t < d.attempt <;>
      simp [classifyCase, rejectionReason, enabledInput, classify, eventKind, h, part, token, old, ignored, accepts]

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

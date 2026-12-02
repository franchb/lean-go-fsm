import UploadContract

open UploadChart

private def part (s : String) : Option UInt32 := do
  let n ← s.toNat?
  guard (n < UInt32.size)
  return n.toUInt32

private def token (s : String) : Option UInt64 := do
  let n ← s.toNat?
  guard (n < UInt64.size)
  return n.toUInt64

private def parse (line : String) : Option Upload.Input := do
  match line.trimAscii.toString.splitOn " " with
  | ["begin", p] => return .Begin (← part p)
  | ["sent", t] => return .Sent (← token t)
  | ["ack", p, t] => return .Ack (← part p) (← token t)
  | ["timeout", t] => return .Timeout (← token t)
  | ["pause"] => return .Pause
  | ["resume", t] => return .Resume (← token t)
  | ["cancel"] => return .Cancel
  | _ => none

private def row (s : Config) (d : Upload.Data) (actions : List Effect) : IO Unit :=
  IO.println <| String.intercalate " " ([stateName s, toString d.part, toString d.attempt] ++ actions.map shortName)

/-- Drive the hierarchy directly, independently of the flat specialization in Go. -/
def main : IO UInt32 := do
  let stdin ← IO.getStdin
  let mut (s, actions) := chart.start
  let mut data : Upload.Data := ⟨0, 0⟩
  row s data actions
  repeat
    let line ← stdin.getLine
    if line.isEmpty then break
    let some input := parse line | throw (IO.userError s!"unknown input {line}")
    let event := UploadContract.signal (Upload.classify data input)
    if (chart.path s.1).any (fun n => (chart.handle n event).isSome) then
      data := match input with
        | .Begin p => {data with part := p}
        | .Resume t | .Sent t => {data with attempt := t}
        | _ => data
    let (next, emitted) := chart.step s event
    s := next
    row s data emitted
  return 0

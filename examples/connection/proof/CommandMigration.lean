import Connection

namespace CommandMigration

open Connection

/-- v1 uses a numeric opcode. v2 uses a named signal. -/
inductive Opcode where | dial | connected | stop | acknowledge | restart

def migrate : Opcode → Event
  | .dial => .Connect
  | .connected => .Ready
  | .stop => .Close
  | .acknowledge => .Ack
  | .restart => .RestartHandshake

abbrev Result := State × Bool × List Action

def original (s : State) (op : Opcode) : Result :=
  let run := fun e => ((step s e).1, enabled s e, (step s e).2)
  match op with
  | .dial => run .Connect
  | .connected => run .Ready
  | .stop => run .Close
  | .acknowledge => run .Ack
  | .restart => run .RestartHandshake

def current (s : State) (e : Event) : Result :=
  let d := stepResult s e
  (d.state, enabled s e, d.actions.toList)

def execute {α : Type} (dispatch : State → α → Result) (s : State) : List α → List Result
  | [] => []
  | c :: cs =>
    let r := dispatch s c
    r :: execute dispatch r.1 cs

namespace Contract

/-- Every legacy opcode preserves destination, acceptance and ordered actions. -/
def dispatch : Prop := ∀ s op, current s (migrate op) = original s op

/-- Migrating an entire pending FIFO preserves every observable decision. -/
def trace : Prop := ∀ s ops,
  execute current s (ops.map migrate) = execute original s ops

end Contract

end CommandMigration

import LeanGoFsm.Migration
import BaselineReasons
import Upload

namespace ReasonComparison
open LeanGoFsm.Migration
abbrev Session := Upload.State × Upload.Data

-- Both versions are generated from the same ordinary dispatch and effect binding.
def step : Step Session Upload.Input Upload.Effect := fun (s, d) i =>
  let r := Upload.stepInput s d i
  ((r.state, r.data), ⟨Upload.enabledInput s d i,
    r.actions.toList.map (Upload.bindEffect s d i r.state r.data)⟩)

def oldID : BaselineReasons.RejectionReason → String
  | .None => "ok" | .Unavailable => "unavailable" | .NonfreshSent => "nonfresh-sent"
  | .NonfreshResume => "nonfresh-resume" | .WrongPart => "wrong-part"
  | .StaleAck => "stale-ack" | .FutureAck => "future-ack" | .WrongTimeout => "wrong-timeout"

def newID : Upload.RejectionReason → String
  | .None => "ok" | .Unavailable => "unavailable" | .NonfreshSent => "nonfresh-sent"
  | .NonfreshResume => "nonfresh-resume" | .WrongPart => "wrong-part"
  | .ExpiredAck => "stale-ack" | .FutureAck => "future-ack" | .WrongTimeout => "wrong-timeout"

def oldReason (s : Session) (i : Upload.Input) :=
  oldID (BaselineReasons.explainInput s.1 s.2 i).reason

def newReason (s : Session) (i : Upload.Input) :=
  newID (Upload.explainInput s.1 s.2 i).reason

def compatible : Prop := Explained.Contract step step oldReason newReason (fun _ => True) id Eq

def continuations : Prop := ∀ s inputs,
  (Explained.run step oldReason s inputs) = (Explained.run step newReason s inputs)
end ReasonComparison

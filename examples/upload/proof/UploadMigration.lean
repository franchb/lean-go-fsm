import LegacyUpload
import Upload
import LeanGoFsm.Migration

namespace UploadMigration
open LeanGoFsm.Migration

/-- The v2 store uses two unsigned 32-bit fields for the attempt identifier. -/
structure Saved where
  state : Upload.State
  part : UInt32
  high : UInt32
  low : UInt32

def save (s : Upload.State) (d : Upload.Data) : Saved :=
  ⟨s, d.part, UInt32.ofNat (d.attempt.toNat / 2^32), d.attempt.toUInt32⟩

def Saved.data (s : Saved) : Upload.Data :=
  ⟨s.part, UInt64.ofNat (s.high.toNat * 2^32 + s.low.toNat)⟩

abbrev Old := LegacyUpload.State × LegacyUpload.Data

def state : LegacyUpload.State → Upload.State
  | .IdleFresh => .IdleFresh
  | .SendingFresh => .SendingFresh
  | .AwaitingAckFresh => .AwaitingAckFresh
  | .CancelledFresh => .CancelledFresh
  | .SendingAfterSending => .SendingAfterSending
  | .AwaitingAckAfterSending => .AwaitingAckAfterSending
  | .PausedAfterSending => .PausedAfterSending
  | .CancelledAfterSending => .CancelledAfterSending
  | .SendingAfterAwaitingAck => .SendingAfterAwaitingAck
  | .AwaitingAckAfterAwaitingAck => .AwaitingAckAfterAwaitingAck
  | .PausedAfterAwaitingAck => .PausedAfterAwaitingAck
  | .CancelledAfterAwaitingAck => .CancelledAfterAwaitingAck
  | .DoneAfterAwaitingAck => .DoneAfterAwaitingAck

def data (d : LegacyUpload.Data) : Upload.Data := ⟨d.part, d.attempt⟩

def input : Upload.Input → LegacyUpload.Input
  | .Begin p => .Begin p | .Sent t => .Sent t | .Ack p t => .Ack p t
  | .Timeout t => .Timeout t | .Pause => .Pause | .Resume t => .Resume t | .Cancel => .Cancel

def action : LegacyUpload.Action → Upload.Action
  | .SendPart => .SendPart | .ArmTimer => .ArmTimer | .CancelTimer => .CancelTimer
  | .Commit => .Commit | .Abandon => .Abandon

def effect (f : LegacyUpload.Effect) : Upload.Effect := ⟨action f.kind, data f.payload⟩

def migrate (s : Old) : Saved := save (state s.1) (data s.2)

def related (o : Old) (n : Saved) : Prop := state o.1 = n.state ∧ data o.2 = n.data

def oldStep : Step Old Upload.Input Upload.Effect := fun (s, d) i =>
  let j := input i
  let r := LegacyUpload.stepInput s d j
  ((r.state, r.data), ⟨LegacyUpload.enabledInput s d j,
    r.actions.toList.map (fun a => effect (LegacyUpload.bindEffect s d j r.state r.data a))⟩)

def newStep : Step Saved Upload.Input Upload.Effect := fun n i =>
  let r := Upload.stepInput n.state n.data i
  (save r.state r.data, ⟨Upload.enabledInput n.state n.data i,
    r.actions.toList.map (Upload.bindEffect n.state n.data i r.state r.data)⟩)

/-- Old contains precisely decoded control constructors and fixed-width data. -/
def futureBehavior : Prop := ∀ (s : Old) (inputs : List Upload.Input),
  related (run oldStep s inputs).1 (run newStep (migrate s) inputs).1 ∧
    (run oldStep s inputs).2 = (run newStep (migrate s) inputs).2

end UploadMigration

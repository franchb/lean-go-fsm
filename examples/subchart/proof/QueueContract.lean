import ScopedDeferral
import Device

namespace QueueContract
open LeanGoFsm.Deferral ScopedDeferral

structure Workflow where
  instanceID : String
  generation : Nat
  state : Device.State

inductive Input where
  | signal (e : Device.Event)
  | configure (value : String)

inductive Effect where
  | transport (a : Device.Action)
  | child (generation : Nat) (value : String)
  | caller (value : String)

def inChild : Device.State → Bool
  | .ProvisionHello | .ProvisionProof | .ReconnectHello | .ReconnectProof => true
  | _ => false

def policy : ScopedDeferral.Policy Workflow Input Effect (String × Nat) where
  capacity := 2
  holding s := s.state == .ReconnectProof || s.state == .ProvisionProof
  deferrable | .configure _ => true | .signal _ => false
  activation s := if inChild s.state then some (s.instanceID, s.generation) else none
  step w
    | .configure v => (w, [if inChild w.state then .child w.generation v else .caller v])
    | .signal e =>
      let (next, actions) := Device.step w.state e
      let generation := if !inChild w.state && inChild next then w.generation + 1 else w.generation
      (⟨w.instanceID, generation, next⟩, actions.map .transport)

def partition : Prop := ∀ {s ds xs}, ScopedDeferral.Execution policy s ds xs → ∀ id,
  (deliveryIDs ds).count id + (ids s.pending).count id + (ids xs).count id =
    if 0 < id ∧ id ≤ s.lastID then 1 else 0

def neverRedelivered : Prop := ∀ {s ds xs}, ScopedDeferral.Execution policy s ds xs → ∀ id ∈ ids xs,
  id ∉ deliveryIDs ds ∧ id ∉ ids s.pending

def restoreScope : Prop :=
  (∀ s, restore policy (save policy s) = some s) ∧
  ∀ (saved : Saved Workflow Input (String × Nat)),
    saved.queueOwner ≠ (save policy saved.snapshot).queueOwner → restore policy saved = none

def configs (q : List (Nat × String)) : List (Command Input) :=
  q.map (fun (id, value) => ⟨id, .configure value⟩)

def applied (generation : Nat) (q : List (Nat × String)) : List (Delivery Input Effect) :=
  q.map (fun (id, value) => ⟨⟨id, .configure value⟩, [.child generation value]⟩)

/-- Replay stays inside the same invocation, including the payload and its effect. -/
def releasedFIFO : Prop := ∀ workflow generation q last,
  let active : Workflow := ⟨workflow, generation, .ReconnectProof⟩
  let next : Workflow := ⟨workflow, generation, .ReconnectHello⟩
  let actions := (Device.step .ReconnectProof .Retry).2.map Effect.transport
  ScopedDeferral.dispatch policy ⟨active, last, configs q⟩ (.signal .Retry) =
    some ⟨⟨next, last + 1, []⟩, ⟨⟨last + 1, .signal .Retry⟩, actions⟩ :: applied generation q, []⟩

/-- Cancel on the proof leaf takes the caller fallback. All pending commands
are discarded in order, and only the cancellation itself is delivered. -/
def ownerCancellation : Prop := ∀ workflow generation last (q : List (Command Input)),
  let active : Workflow := ⟨workflow, generation, .ReconnectProof⟩
  let caller : Workflow := ⟨workflow, generation, .Offline⟩
  let actions := (Device.step .ReconnectProof .Cancel).2.map Effect.transport
  ScopedDeferral.dispatch policy ⟨active, last, q⟩ (.signal .Cancel) =
    some ⟨⟨caller, last + 1, []⟩, [⟨⟨last + 1, .signal .Cancel⟩, actions⟩], q⟩

def differentActivation : Prop := ∀ owner (next : Workflow) last (q : List (Command Input)),
  policy.activation next ≠ owner →
    drain policy owner next last q = ⟨⟨next, last, []⟩, [], q⟩

end QueueContract

import Device

namespace DeviceContract
open Device Handshake

def location : State → Location
  | .Ready => .inl .Ready
  | .Provisioning => .inl .Provisioning
  | .Reconnecting => .inl .Reconnecting
  | .Provisioned => .inl .Provisioned
  | .Denied => .inl .Denied
  | .Online => .inl .Online
  | .Backoff => .inl .Backoff
  | .ProvisionCancelled => .inl .ProvisionCancelled
  | .Offline => .inl .Offline
  | .ProvisionHello => .inr (.Provision, .Hello, ())
  | .ProvisionProof => .inr (.Provision, .Proof, ())
  | .ReconnectHello => .inr (.Reconnect, .Hello, ())
  | .ReconnectProof => .inr (.Reconnect, .Proof, ())

def signal : Event → Signal
  | .Provision => .Provision
  | .Reconnect => .Reconnect
  | .Fresh => .Fresh
  | .Resume => .Resume
  | .Advance => .Advance
  | .Retry => .Retry
  | .Accept => .Accept
  | .Reject => .Reject
  | .Cancel => .Cancel

def effect : Action → Effect
  | .AwaitRequest => .AwaitRequest
  | .BeginCall => .BeginCall
  | .OpenSocket => .OpenSocket
  | .CloseSocket => .CloseSocket
  | .BeginHandshake => .BeginHandshake
  | .EndHandshake => .EndHandshake
  | .SendHello => .SendHello
  | .CancelHello => .CancelHello
  | .CheckProof => .CheckProof
  | .CancelProof => .CancelProof
  | .ResetHandshake => .ResetHandshake
  | .RecordSuccess => .RecordSuccess
  | .RecordFailure => .RecordFailure
  | .RegisterDevice => .RegisterDevice
  | .Quarantine => .Quarantine
  | .RestoreTraffic => .RestoreTraffic
  | .ScheduleRetry => .ScheduleRetry
  | .DiscardEnrollment => .DiscardEnrollment
  | .StopReconnect => .StopReconnect
  | .NotifyCaller => .NotifyCaller

def startup : Prop :=
  location startResult.state = .inl workflows.initial ∧ initialState = startResult.state ∧
  startResult.actions.toList.map effect = workflows.enter workflows.initial

/-- Every input trace of the extracted API agrees with the synchronous caller and
child interpreter, including when starting at any persistable child location. -/
def traceAgreement : Prop := ∀ s es,
  (location (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    (child.composed workflows).runFrom (location s) (es.map signal)

/-- Also compare the two interpreters from any caller/child configuration, independently of reachability. -/
def inliningAgreement : Prop := ∀ (s : Location) (es : List Signal),
  (child.inlined workflows).runFrom s es = (child.composed workflows).runFrom s es

def enabledAgreement : Prop := ∀ s e, enabled s e =
  (child.inlineEdge workflows (location s) (signal e)).isSome

/-- Pin both cancellation routes to the public extracted state and action order. -/
def cancelProofPhase : Prop :=
  step .ProvisionProof .Cancel = (.ProvisionCancelled,
    [.CancelProof, .EndHandshake, .CloseSocket, .DiscardEnrollment, .NotifyCaller]) ∧
  step .ReconnectProof .Cancel = (.Offline,
    [.CancelProof, .EndHandshake, .CloseSocket, .StopReconnect, .NotifyCaller])

def helloConsumesCancel : Prop := ∀ site : Site,
  let s : State := match site with | .Provision => .ProvisionHello | .Reconnect => .ReconnectHello
  enabled s .Cancel = true ∧ step s .Cancel = (s, [])

/-- Without a wildcard, every active call retains the original child-first, then owner selection. -/
def exactOnlyCalls : Prop := ∀ (L N E A Entry Exit P Site : Type) k
    (c : LeanGoFsm.Subchart L N E A Entry Exit k) (p : LeanGoFsm.Subchart.Caller P Site E A Entry Exit),
    c.chart.wildcard = none → ∀ site leaf e,
    c.activeRule p site leaf e = match c.chart.selectHandler leaf e with
      | some childRule => some (.inl childRule)
      | none => (p.ownerFallback site e).map Sum.inr

/-- A named owner route unwinds the active child even if a child wildcard can handle the event. -/
def ownerBeforeWildcard : Prop := ∀ (L N E A Entry Exit P Site : Type) [DecidableEq N] k
    (c : LeanGoFsm.Subchart L N E A Entry Exit k) (p : LeanGoFsm.Subchart.Caller P Site E A Entry Exit)
    site (s : LeanGoFsm.Statechart.Config L N k) e dest actions,
    (∀ n ∈ c.chart.path s.1, c.chart.handle n e = none) →
    p.ownerFallback site e = some (dest, actions) →
    c.dispatch p (.inr (site, s)) e = (.inl dest, (c.chart.path s.1).reverse.flatMap c.chart.exitActions ++
      (p.ownerExit site ++ actions ++ p.enter dest))

/-- With neither a named child nor an owner route, the wildcard resets Proof at either call site. -/
def wildcardRestart : Prop := ∀ site : Site,
  let proof : State := match site with | .Provision => .ProvisionProof | .Reconnect => .ReconnectProof
  let hello : State := match site with | .Provision => .ProvisionHello | .Reconnect => .ReconnectHello
  enabled proof .Fresh = true ∧ step proof .Fresh = (hello, [.CancelProof, .ResetHandshake, .SendHello])

end DeviceContract

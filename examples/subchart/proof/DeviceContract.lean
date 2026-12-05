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
  | .NotifyCaller => .NotifyCaller

def startup : Prop :=
  location startResult.state = .inl workflows.initial ∧ initialState = startResult.state ∧
  startResult.actions.toList.map effect = workflows.enter workflows.initial

/-- Every input trace of the extracted API agrees with the synchronous caller and
child interpreter, including when starting at any persistable child location. -/
def traceAgreement : Prop := ∀ s es,
  (location (machine.runFrom s es).1, (machine.runFrom s es).2.map effect) =
    (child.composed workflows).runFrom (location s) (es.map signal)

def enabledAgreement : Prop := ∀ s e, enabled s e =
  (child.inlineEdge workflows (location s) (signal e)).isSome

end DeviceContract

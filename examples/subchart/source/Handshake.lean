import LeanGoFsm.Subchart

namespace Handshake
open LeanGoFsm

inductive Leaf where | Hello | Proof | Passed | Failed deriving DecidableEq, Repr
inductive Node where | Session | Hello | Proof | Passed | Failed deriving DecidableEq
inductive Port where | fresh | resume
inductive Outcome where | success | failure
inductive Site where | Provision | Reconnect deriving DecidableEq, Repr
inductive Phase where | Ready | Provisioning | Reconnecting | Provisioned | Denied | Online | Backoff | ProvisionCancelled | Offline
  deriving DecidableEq, Repr
inductive Signal where | Provision | Reconnect | Fresh | Resume | Advance | Retry | Accept | Reject | Cancel
  deriving DecidableEq, Repr
inductive Effect where
  | AwaitRequest | BeginCall | OpenSocket | CloseSocket | BeginHandshake | EndHandshake
  | SendHello | CancelHello | CheckProof | CancelProof | ResetHandshake | RecordSuccess | RecordFailure
  | RegisterDevice | Quarantine | RestoreTraffic | ScheduleRetry | DiscardEnrollment | StopReconnect | NotifyCaller
  deriving DecidableEq, Repr

instance : Fintype Leaf := ⟨[.Hello, .Proof, .Passed, .Failed], by intro l; cases l <;> decide⟩
instance : Fintype Node := ⟨[.Session, .Hello, .Proof, .Passed, .Failed], by intro n; cases n <;> decide⟩
instance : Fintype Site := ⟨[.Provision, .Reconnect], by intro s; cases s <;> decide⟩
instance : Fintype Phase := ⟨[.Ready, .Provisioning, .Reconnecting, .Provisioned, .Denied, .Online, .Backoff, .ProvisionCancelled, .Offline],
  by intro p; cases p <;> decide⟩
instance : Fintype Signal := ⟨[.Provision, .Reconnect, .Fresh, .Resume, .Advance, .Retry, .Accept, .Reject, .Cancel],
  by intro e; cases e <;> decide⟩
instance : Fintype Effect := ⟨[.AwaitRequest, .BeginCall, .OpenSocket, .CloseSocket, .BeginHandshake,
  .EndHandshake, .SendHello, .CancelHello, .CheckProof, .CancelProof, .ResetHandshake, .RecordSuccess,
  .RecordFailure, .RegisterDevice, .Quarantine, .RestoreTraffic, .ScheduleRetry, .DiscardEnrollment, .StopReconnect, .NotifyCaller],
  by intro a; cases a <;> decide⟩

def child : Subchart Leaf Node Signal Effect Port Outcome 0 where
  chart := {
    initial := .Hello
    path := fun l => [.Session, match l with
      | .Hello => .Hello | .Proof => .Proof | .Passed => .Passed | .Failed => .Failed]
    initialLeaf := fun | .Session | .Hello => .Hello | .Proof => .Proof | .Passed => .Passed | .Failed => .Failed
    slot := fun _ => none
    entry := fun | .Session => [.BeginHandshake] | .Hello => [.SendHello] | .Proof => [.CheckProof] | _ => []
    exitActions := fun | .Session => [.EndHandshake] | .Hello => [.CancelHello] | .Proof => [.CancelProof] | _ => []
    handle := fun
      | .Session, .Retry => some (.internal .Hello [.ResetHandshake])
      | .Session, .Reject => some (.internal .Failed [.RecordFailure])
      | .Hello, .Cancel => some (.stay [])
      | .Hello, .Advance => some (.external (.direct .Proof) [])
      | .Proof, .Accept => some (.external (.direct .Passed) [.RecordSuccess])
      | _, _ => none
    wildcard := some fun n e => match n, e with
      | .Proof, .Fresh | .Proof, .Cancel | .Hello, .Cancel =>
        some (.external (.direct .Hello) [.ResetHandshake])
      | _, _ => none }
  entryLeaf | .fresh => .Hello | .resume => .Proof
  exitPort | .Passed => some .success | .Failed => some .failure | _ => none
  liveEntry := by intro p; cases p <;> rfl

theorem wellFormed : child.chart.WellFormed := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · intro l; cases l <;> decide
  · intro n; cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro l n; cases l <;> cases n <;> decide
  · intro n m; cases n <;> cases m <;> decide
  · intro _ _ i; exact Fin.elim0 i

def workflows : Subchart.Caller Phase Site Signal Effect Port Outcome where
  initial := .Ready
  enter | .Ready => [.AwaitRequest] | .Provisioning | .Reconnecting => [] | _ => [.NotifyCaller]
  leave _ := []
  ownerEntry _ := [.OpenSocket]
  ownerExit _ := [.CloseSocket]
  handle
    | .Ready, .Provision => some (.inl .Provisioning, [])
    | .Ready, .Reconnect | .Offline, .Reconnect => some (.inl .Reconnecting, [])
    | .Provisioning, .Fresh => some (.inr (.Provision, .fresh), [.BeginCall])
    | .Provisioning, .Resume => some (.inr (.Provision, .resume), [.BeginCall])
    | .Reconnecting, .Fresh => some (.inr (.Reconnect, .fresh), [.BeginCall])
    | .Reconnecting, .Resume => some (.inr (.Reconnect, .resume), [.BeginCall])
    | _, _ => none
  continuation
    | .Provision, .success => (.Provisioned, [.RegisterDevice])
    | .Provision, .failure => (.Denied, [.Quarantine])
    | .Reconnect, .success => (.Online, [.RestoreTraffic])
    | .Reconnect, .failure => (.Backoff, [.ScheduleRetry])

  ownerFallback
    | .Provision, .Cancel => some (.ProvisionCancelled, [.DiscardEnrollment])
    | .Reconnect, .Cancel => some (.Offline, [.StopReconnect])
    | _, _ => none

abbrev Location := Subchart.Location Phase Site Leaf Node 0

def name [Repr T] (x : T) := ((reprStr x).splitOn ".").getLast!

def stateName : Location → String
  | .inl p => name p
  | .inr (site, leaf, _) => name site ++ name leaf

def table := child.table workflows wellFormed stateName name name
end Handshake

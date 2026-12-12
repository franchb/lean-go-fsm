import Saga

namespace CheckoutService

inductive Phase where
  | created | charging | reserving | ready | shipping | delivered | rollback
  deriving DecidableEq

structure State where
  phase : Phase
  confirmed : List String

inductive Input where
  | pay | chargeOK | reserved | ship | delivered | failed

def initial : State := ⟨.created, []⟩

def step (s : State) (i : Input) : State :=
  match s.phase, i with
  | .created, .pay => {s with phase := .charging}
  | .charging, .chargeOK => ⟨.reserving, s.confirmed ++ ["refund"]⟩
  | .reserving, .reserved => ⟨.ready, s.confirmed ++ ["release"]⟩
  | .ready, .ship => {s with phase := .shipping}
  | .shipping, .delivered => {s with phase := .delivered}
  | .shipping, .failed => {s with phase := .rollback}
  | _, _ => s

def valid (s : State) : Prop :=
  s.confirmed = match s.phase with
    | .created | .charging => []
    | .reserving => ["refund"]
    | _ => ["refund","release"]

def closed (r : Saga.Rollback) := r.pending = []

namespace Contract

def confirmed : Prop := ∀ inputs : List Input,
  let s := inputs.foldl step initial
  valid s ∧ ((step s .ship).phase = .shipping → "refund" ∈ s.confirmed)

def reverse : Prop := ∀ (inputs : List Input) acks,
  let s := inputs.foldl step initial
  s.phase = .rollback →
    let r := Saga.run (Saga.fail s.confirmed) acks
    r.done ++ r.pending = ["release","refund"] ∧
      (closed r ↔ r.done = ["release","refund"])

def matching : Prop := ∀ r key, ¬ closed r → closed (Saga.ack r key) →
  r.pending = [key]
end Contract
end CheckoutService

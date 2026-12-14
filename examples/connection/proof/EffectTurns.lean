import Connection

namespace EffectTurns

structure Effect where
  run : String
  version : Nat
  index : Nat
  deriving DecidableEq

structure Head where
  effect : Effect
  tail : List Effect

structure Claim where
  acknowledged : Bool
  arrivals : List Head

/-- Model the next eligible heads after claiming a lease, once that lease
is either acknowledged or expires. Ineligible runs are outside the bound. -/
def remaining (h : Head) (ack : Bool) : List Head :=
  if ack then
    match h.tail with
    | [] => []
    | e :: es => [⟨e, es⟩]
  else [h]

def claims (turns : Nat → Claim) : Nat → List Head → List Effect
  | 0, _ => []
  | _ + 1, [] => []
  | n + 1, h :: waiting =>
    h.effect :: claims (fun i => turns (i+1)) n
      (waiting ++ remaining h (turns 0).acknowledged ++ (turns 0).arrivals)

namespace Contract

/-- A continuously eligible head behind k eligible runs is claimed within k+1
serial turns, even if every earlier action is retried. New work joins at the tail. -/
def service : Prop := ∀ turns (prefixRuns : List Head) h others,
  claims turns (prefixRuns.length + 1) (prefixRuns ++ h :: others) =
    prefixRuns.map Head.effect ++ [h.effect]

/-- An expired lease retains the exact original identity ahead of all successors. -/
def redelivery : Prop := ∀ h, remaining h false = [h]

/-- Each acknowledgement removes exactly the first effect from that run. -/
def fifo : Prop := ∀ h, (remaining h true).flatMap (fun next => next.effect :: next.tail) = h.tail

end Contract

end EffectTurns

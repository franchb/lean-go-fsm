import Portable

namespace RetryLimit

open Portable

structure Head where
  business : Row
  remaining : Nat
  failures : Nat

/-- Count only a recorded handler failure. The store prevents a further
automatic attempt once the remaining budget reaches zero. -/
def fail (h : Head) : Head :=
  if h.remaining = 0 then h
  else { h with remaining := h.remaining - 1, failures := h.failures + 1 }

def poll (h : Head) : Nat → Head
  | 0 => h
  | n + 1 => fail (poll h n)

namespace Contract

/-- Repeated polling records at most the configured number of failures. -/
def bound : Prop := ∀ row cap n,
  (poll ⟨row,cap,0⟩ n).failures ≤ cap

/-- An exhausted budget stops automatic retry even across extra polls. -/
def exhausted : Prop := ∀ row cap n, cap ≤ n →
  let h := poll ⟨row,cap,0⟩ n
  h.remaining = 0 ∧ fail h = h

/-- All failed polls preserve the original FIFO, snapshot, version, receipts and effects. -/
def preserve : Prop := ∀ h n, (poll h n).business = h.business

end Contract

end RetryLimit

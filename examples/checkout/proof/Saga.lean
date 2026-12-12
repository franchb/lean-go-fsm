import Checkout

namespace Saga

structure Rollback where
  done : List String
  pending : List String

def fail (confirmed : List String) : Rollback := ⟨[], confirmed.reverse⟩

def ack (r : Rollback) (key : String) : Rollback :=
  match r.pending with
  | [] => r
  | x :: xs => if x = key then ⟨r.done ++ [x], xs⟩ else r

def run (r : Rollback) (keys : List String) := keys.foldl ack r

namespace Contract

def reverseOrder : Prop := ∀ confirmed keys,
  let r := run (fail confirmed) keys
  r.done ++ r.pending = confirmed.reverse

def noDuplicate : Prop := ∀ (confirmed : List String) keys, confirmed.Nodup →
  (run (fail confirmed) keys).done.Nodup

def matchingOnly : Prop := ∀ r key, r.pending.head? ≠ some key → ack r key = r

def complete : Prop := ∀ confirmed,
  run (fail confirmed) confirmed.reverse = ⟨confirmed.reverse, []⟩

end Contract
end Saga

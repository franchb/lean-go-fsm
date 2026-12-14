import Cancellation

namespace Cancellation.Proofs

private theorem stays (s : Mode) (es : List Input) (h : stopped s) :
    stopped (es.foldl step s) := by
  induction es generalizing s with
  | nil => exact h
  | cons e es ih =>
    apply ih
    cases s <;> cases e <;> simp_all [step, stopped]
    split <;> split at * <;> simp_all

theorem sealed : Contract.sealed := by
  intro done flight events undo
  have h := stays (cancel done flight) events (by cases flight <;> simp [cancel, stopped])
  refine ⟨h, ?_⟩
  cases hs : events.foldl step (cancel done flight) <;> simp_all [stopped, step]

theorem settlement : Contract.settlement := by
  intro done key undo success
  cases success <;> simp [step, cancel, Saga.fail]

private theorem replay (r : Saga.Rollback) (keys : List String) :
    keys.foldl (fun s k => step s (.ack k)) (.reversing r : Mode) = .reversing (Saga.run r keys) := by
  induction keys generalizing r with
  | nil => rfl
  | cons k ks ih => exact ih (Saga.ack r k)

theorem reverseOrder : Contract.reverseOrder := by
  intro done keys
  exact ⟨_, replay (Saga.fail done) keys, Saga.Proofs.reverse_order done keys⟩

theorem stale : Contract.stale := by
  intro done key undo other ok h
  simp [step, cancel, h]

end Cancellation.Proofs

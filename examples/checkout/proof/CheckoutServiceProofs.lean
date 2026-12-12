import CheckoutService
import SagaProofs

namespace CheckoutService.Proofs

private theorem preserves (s : State) (ok : valid s) (i : Input) :
    valid (step s i) := by
  rcases s with ⟨phase,stack⟩
  cases phase <;> cases i <;> simp_all [step,valid]

private theorem invariant (xs : List Input) (s : State) (h : valid s) :
    valid (xs.foldl step s) := by
  induction xs generalizing s with
  | nil => exact h
  | cons i xs ih => exact ih _ (preserves s h i)

theorem confirmed : Contract.confirmed := by
  intro inputs
  have h := invariant inputs initial rfl
  refine ⟨h, ?_⟩
  generalize List.foldl step initial inputs = s at *
  rcases s with ⟨p,stack⟩
  cases p <;> simp_all [step,valid]

theorem reverse : Contract.reverse := by
  intro inputs acks
  intro s
  intro failed r
  have h : valid s := (confirmed inputs).1
  have exactStack : s.confirmed = ["refund","release"] := by
    change s.phase = .rollback at failed
    simpa [valid,failed] using h
  have order := Saga.Proofs.reverse_order s.confirmed acks
  rw [show s.confirmed.reverse = ["release","refund"] by rw [exactStack]; rfl] at order
  change r.done ++ r.pending = ["release", "refund"] at order
  refine ⟨order, ?_⟩
  unfold closed
  constructor
  · intro empty
    simpa only [empty, List.append_nil] using order
  · intro done
    rw [done] at order
    simpa using order

theorem matching : Contract.matching := by
  intro r key pending close
  cases hp : r.pending with
  | nil => exact False.elim (pending hp)
  | cons x xs =>
    by_cases eq : x = key
    · simp [closed,Saga.ack,hp,eq] at close
      simp [close,eq]
    · simp [closed,Saga.ack,hp,eq] at close

end CheckoutService.Proofs

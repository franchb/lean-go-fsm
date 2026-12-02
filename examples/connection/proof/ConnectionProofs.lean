import ConnectionContract

namespace ConnectionProofs
open Connection ConnectionContract

private def remaining : State → Nat
  | .Idle | .Connecting => 1
  | _ => 0

private theorem consumed (s : State) (e : Event) :
    (step s e).2.count .Open + remaining (step s e).1 ≤ remaining s := by
  cases s <;> cases e <;> decide

private theorem countRun (s : State) (es : List Event) :
    (machine.runFrom s es).2.count .Open ≤ remaining s := by
  induction es generalizing s with
  | nil => exact Nat.zero_le _
  | cons e es ih =>
    change ((step s e).2 ++ (machine.runFrom (step s e).1 es).2).count .Open ≤ remaining s
    rw [List.count_append]
    exact Nat.le_trans (Nat.add_le_add_left (ih _) _) (consumed s e)

theorem no_double_open : noDoubleOpen := fun es => countRun _ es
theorem close_always_reachable : closeReachable := by unfold closeReachable; decide +kernel
theorem close_in_two : closeTerminates := by intro s _; cases s <;> decide +kernel

end ConnectionProofs

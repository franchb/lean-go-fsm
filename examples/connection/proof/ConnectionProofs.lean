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

private theorem one_step (s : State) (e : Event) :
    (config (step s e).1, (step s e).2.map effect) =
      ConnectionChart.chart.step (config s) (signal e) := by
  cases s <;> cases e <;> rfl

theorem flat_trace_agreement : chartAgreement := by
  intro s es
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simp only [List.map_cons, LeanGoFsm.Statechart.runFrom, ← one_step,
      LeanGoFsm.Machine.runFrom, List.map_append]
    rw [← ih (step s e).1]
    rfl

theorem restart_keeps_socket : restartKeepsSocket := by intro s; cases s <;> decide +kernel

theorem handshake_deadline : handshakeDeadline := by
  constructor
  · intro s e; cases s <;> cases e <;> decide +kernel
  · rfl

theorem deferred_ids_accounted : deferredAccounting := fun h id => h.exactly_once client id

theorem deferred_replay_fifo : deferredFIFO := fun h next => h.release_in_order client next

theorem handshake_releases_in_order : handshakeRelease := fun _ _ _ => ⟨rfl, rfl, rfl, rfl⟩

end ConnectionProofs

import TransferContract

namespace TransferProofs
open TransferContract LeanGoFsm

theorem entry_modes : entryModes := by intro d; cases d <;> decide

theorem slot_resolution : slotResolution := by
  intro L N E A inst k c s e source owner actions i selected slot
  dsimp only
  rw [c.history_target s e selected]
  cases saved : (c.step s e).1.2.get i <;> cases fallback : c.historyDefault owner <;>
    simp [Statechart.historyLeaf, slot, saved, fallback]

private theorem traces_from_steps [DecidableEq S] [Fintype S] [Fintype E]
    (m : Machine S E A) (d : HistoryDepth) (cfg : S → TransferChart.Config)
    (sig : E → TransferChart.Signal) (act : A → TransferChart.Effect)
    (one : ∀ s e, (cfg (m.step s e).1, (m.step s e).2.map act) =
      (TransferChart.chart d).step (cfg s) (sig e)) (s : S) (es : List E) :
    (cfg (m.runFrom s es).1, (m.runFrom s es).2.map act) =
      (TransferChart.chart d).runFrom (cfg s) (es.map sig) := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simp only [List.map_cons, Statechart.runFrom, ← one, Machine.runFrom, List.map_append]
    rw [← ih (m.step s e).1]

theorem trace_agreement : traceAgreement := by
  apply traces_from_steps Transfer.machine .deep config signal effect
  intro s e; cases s <;> cases e <;> rfl

theorem shallow_trace_agreement : shallowTraceAgreement := by
  apply traces_from_steps ShallowTransfer.machine .shallow shallowConfig shallowSignal shallowEffect
  intro s e; cases s <;> cases e <;> rfl

end TransferProofs

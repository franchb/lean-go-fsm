import DeviceContract

namespace DeviceProofs
open LeanGoFsm Device Handshake DeviceContract

theorem startup_agreement : startup := ⟨rfl, rfl, rfl⟩

private theorem one_step (s : State) (e : Event) :
    (location (step s e).1, (step s e).2.map effect) =
      (child.inlined workflows).step (location s) (signal e) := by
  rw [Subchart.inlined_step]
  cases s <;> cases e <;> rfl

theorem inlining_agreement : inliningAgreement := Subchart.inlined_runFrom child workflows

theorem port_trace_agreement : traceAgreement := by
  intro s es
  rw [← inlining_agreement]
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simp only [List.map_cons, Machine.runFrom, ← one_step, List.map_append]
    rw [← ih (step s e).1]
    rfl

theorem enabled_agreement : enabledAgreement := by intro s e; cases s <;> cases e <;> rfl

theorem proof_phase_cancellation : cancelProofPhase := ⟨rfl, rfl⟩

theorem hello_consumes_cancel : helloConsumesCancel := by intro site; cases site <;> exact ⟨rfl, rfl⟩

end DeviceProofs

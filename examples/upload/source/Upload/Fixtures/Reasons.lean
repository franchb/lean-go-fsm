import Upload.Fixtures

namespace Upload.Fixtures.Reasons

def observableReasons : List RejectionReason :=
  [.Unavailable, .NonfreshSent, .NonfreshResume, .WrongPart, .StaleAck, .FutureAck, .WrongTimeout]

/-- The overlap tests wrong-part precedence while the terminal command tests availability. -/
def reasonWitnesses : List (List Input) := witnesses ++ [
  [.Begin 42, .Sent 7, .Pause, .Resume 8, .Ack 41 7, .Ack 42 8, .Ack 42 8]
]

private def afterPrefix (inputs : List Input) : State × Data :=
  inputs.foldl (fun (s, d) i => let r := stepInput s d i; (r.state, r.data)) (initialState, initialData)

theorem rejection_covered (inputs : List Input) (i : Input) :
    let (s, d) := afterPrefix inputs
    enabledInput s d i = false → (explainInput s d i).reason ∈ observableReasons := by
  obtain ⟨s, d⟩ := afterPrefix inputs
  intro rejected
  have denied := (guard_agreement s d i).trans rejected
  cases h : rejectionReason s d i <;> simp [explainInput, h, observableReasons]
  cases i <;> simp [classifyCase, h, accepts] at denied

end Upload.Fixtures.Reasons

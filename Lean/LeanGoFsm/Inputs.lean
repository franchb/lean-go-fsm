import LeanGoFsm.Core

namespace LeanGoFsm

/-- A total classifier partitions typed inputs into finite events. Application
data and input payloads need no finite enumeration. -/
structure InputPolicy (S D I E : Type) where
  classify : D → I → E
  update : S → D → I → E → D

namespace Machine
variable [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A) (p : InputPolicy S D I E)

def stepInput (s : S) (d : D) (i : I) : (S × D) × List A :=
  let e := p.classify d i
  let (next, actions) := m.step s e
  ((next, p.update s d i e), actions)

def runInputs (s : S) (d : D) : List I → (S × D) × List A
  | [] => ((s, d), [])
  | i :: rest =>
    let ((next, data), actions) := m.stepInput p s d i
    let (last, later) := runInputs next data rest
    (last, actions ++ later)

def classifiedEvents (s : S) (d : D) : List I → List E
  | [] => []
  | i :: rest =>
    let e := p.classify d i
    e :: classifiedEvents (m.step s e).1 (p.update s d i e) rest

/-- Every typed input stream has the same control state and action trace as its
finite event abstraction, including classifications that depend on previous inputs. -/
theorem classified_trace (s : S) (d : D) (inputs : List I) :
    ((m.runInputs p s d inputs).1.1, (m.runInputs p s d inputs).2) =
      m.runFrom s (m.classifiedEvents p s d inputs) := by
  induction inputs generalizing s d with
  | nil => rfl
  | cons i rest ih =>
    simp only [runInputs, stepInput, classifiedEvents, runFrom]
    rw [← ih]

end Machine
end LeanGoFsm

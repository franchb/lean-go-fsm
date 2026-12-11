import LeanGoFsm.Core
import LeanGoFsm.GuardedChoice

namespace LeanGoFsm.FaultChoice

/-- A guard receives the external policy observation as part of its input. -/
inductive Verdict (F : Type) where
  | pass | miss | fault (code : F)
  deriving DecidableEq

structure Row (I F B : Type) where
  name : String
  guard : I → Verdict F
  branch : B

/-- Evaluate guards in order. Only a miss continues to the next guard.
A fault selects its error route before the fallback can run. -/
def select [Fintype F] (rows : List (Row I F B)) (x : I) (fallback : B) : Except F B :=
  match rows with
  | [] => .ok fallback
  | row :: rest => match row.guard x with
    | .pass => .ok row.branch
    | .miss => select rest x fallback
    | .fault code => .error code

def Row.boolean (row : Row I F B) : GuardedChoice.Row I B :=
  ⟨row.name, fun x => match row.guard x with | .pass => true | _ => false, row.branch⟩

theorem fault_free_agreement [Fintype F] (rows : List (Row I F B)) (x : I) (fallback : B)
    (clean : ∀ row ∈ rows, ∀ code, row.guard x ≠ .fault code) :
    select rows x fallback = .ok (GuardedChoice.select (rows.map Row.boolean) none x fallback) := by
  induction rows with
  | nil => rfl
  | cons row rest ih =>
    cases h : row.guard x with
    | pass => simp [select, GuardedChoice.select, Row.boolean, h]
    | miss =>
      simpa [select, GuardedChoice.select, Row.boolean, h] using ih (fun r hr => clean r (by simp [hr]))
    | fault code => exact (clean row (by simp) code h).elim

variable {S F P R : Type}

/-- Each region can propose a normal change or select a fault. Evaluate each
against the original snapshot, then call exactly one commit function. -/
def proposals (before : S) : List (S → Except F P) → Except F (List P)
  | [] => .ok []
  | region :: rest => do
    let p ← region before
    return p :: (← proposals before rest)

def dispatch (before : S) (regions : List (S → Except F P))
    (normal : S → List P → R) (onFault : S → F → R) : R :=
  match proposals before regions with
  | .ok plans => normal before plans
  | .error code => onFault before code

theorem first_fault (before : S) (earlier later : List (S → Except F P))
    (region : S → Except F P) (code : F)
    (clean : ∀ r ∈ earlier, ∃ p, r before = .ok p) (faulted : region before = .error code) :
    proposals before (earlier ++ region :: later) = .error code := by
  induction earlier with
  | nil => simp [proposals, faulted]; rfl
  | cons r rs ih =>
    obtain ⟨p, hp⟩ := clean r (by simp)
    simp [proposals, hp, ih (fun a ha => clean a (by simp [ha]))]
    rfl

theorem discard_on_fault (before : S) (earlier later : List (S → Except F P))
    (region : S → Except F P) (code : F)
    (normal : S → List P → R) (onFault : S → F → R)
    (clean : ∀ r ∈ earlier, ∃ p, r before = .ok p) (faulted : region before = .error code) :
    dispatch before (earlier ++ region :: later) normal onFault = onFault before code := by
  simp [dispatch, first_fault before earlier later region code clean faulted]

end LeanGoFsm.FaultChoice

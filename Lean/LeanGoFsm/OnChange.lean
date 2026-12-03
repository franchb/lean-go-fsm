import LeanGoFsm.Core

namespace LeanGoFsm

inductive PredicateChange where
  | becameTrue | becameFalse
  deriving DecidableEq, Repr

instance : Fintype PredicateChange :=
  ⟨[.becameTrue, .becameFalse], by intro x; cases x <;> decide⟩

/-- A Boolean predicate can cross at most one boundary during one step. -/
def PredicateChange.between : Bool → Bool → List PredicateChange
  | false, true => [.becameTrue]
  | true, false => [.becameFalse]
  | _, _ => []

@[simp] theorem PredicateChange.between_self (b : Bool) : between b b = [] := by
  cases b <;> rfl

namespace Machine
variable [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A) (p : S → Bool)

/-- Append a separately tagged action when the predicate on the base state changes. -/
def onChange : Machine S E (A ⊕ PredicateChange) where
  init := m.init
  step s e :=
    let (t, out) := m.step s e
    (t, out.map Sum.inl ++ (PredicateChange.between (p s) (p t)).map Sum.inr)

/-- The original actions come first, followed by exactly the indicated crossing. -/
theorem onChange_step (s : S) (e : E) :
    let (t, out) := m.step s e
    (m.onChange p).step s e = (t, out.map Sum.inl ++
      (if p s = p t then [] else [.inr (if p t then .becameTrue else .becameFalse)])) := by
  dsimp [onChange]
  cases p s <;> cases p (m.step s e).1 <;> simp [PredicateChange.between]

/-- Compute the crossing sequence from successive base states, starting at the
actual given state (which may have been restored). -/
def predicateChanges (s : S) : List E → List PredicateChange
  | [] => []
  | e :: es =>
    let t := (m.step s e).1
    PredicateChange.between (p s) (p t) ++ predicateChanges t es

private theorem discardAll (xs : List α) : xs.filterMap (fun _ => (none : Option β)) = [] := by
  induction xs <;> simp [*]

theorem onChange_runFrom_base (s : S) (es : List E) :
    let r := (m.onChange p).runFrom s es
    (r.1, r.2.filterMap Sum.getLeft?) = m.runFrom s es := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simpa [onChange, runFrom, List.filterMap_map, Function.comp_def, Sum.getLeft?, discardAll] using
      congrArg (fun (r : S × List A) => (r.1, (m.step s e).2 ++ r.2)) (ih (m.step s e).1)

theorem onChange_runFrom_changes (s : S) (es : List E) :
    ((m.onChange p).runFrom s es).2.filterMap Sum.getRight? = m.predicateChanges p s es := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    simpa [onChange, runFrom, predicateChanges, List.filterMap_map, Function.comp_def,
      Sum.getRight?, discardAll] using
      congrArg (fun xs => PredicateChange.between (p s) (p (m.step s e).1) ++ xs) (ih (m.step s e).1)

end Machine
end LeanGoFsm

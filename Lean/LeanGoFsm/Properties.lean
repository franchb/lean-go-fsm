import LeanGoFsm.Core

namespace LeanGoFsm.Machine
variable [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A)

/-- All event sequences of length at most n, including the empty sequence. -/
private def words (E : Type) [Fintype E] : Nat → List (List E)
  | 0 => [[]]
  | n + 1 => [] :: (Fintype.elems (α := E)).flatMap (fun e => (words E n).map (e :: ·))

private theorem mem_words {es : List E} {n : Nat} : es ∈ words E n ↔ es.length ≤ n := by
  induction n generalizing es with
  | zero => cases es <;> simp [words]
  | succ n ih =>
    cases es with
    | nil => simp [words]
    | cons e es => simp [words, List.mem_flatMap, ih, Fintype.complete]

def bounded_reach (target : S → Bool) (n : Nat) :=
  m.AllReachable fun s => ∃ es, es.length ≤ n ∧ target (m.runFrom s es).1 = true

instance (target : S → Bool) (n : Nat) : Decidable (m.bounded_reach target n) := by
  letI (s : S) : Decidable (∃ es, es.length ≤ n ∧ target (m.runFrom s es).1 = true) :=
    decidable_of_iff (∃ es ∈ words E n, target (m.runFrom s es).1 = true)
      (by simp only [mem_words])
  exact m.decideAllReachable _

/-- Track a finite observation of the action trace without changing any transition. -/
def observe [DecidableEq T] [Fintype T] (initial : T) (update : T → A → T) :
    Machine (S × T) E A where
  init := (m.init, initial)
  step := fun (s, t) e =>
    let (next, actions) := m.step s e
    ((next, actions.foldl update t), actions)

theorem observe_runFrom [DecidableEq T] [Fintype T] (initial : T) (update : T → A → T)
    (s : S) (t : T) (es : List E) :
    ((m.observe initial update).runFrom (s, t) es).1 =
      ((m.runFrom s es).1, (m.runFrom s es).2.foldl update t) := by
  induction es generalizing s t with
  | nil => rfl
  | cons e es ih => simp only [runFrom, observe, List.foldl_append] at *; apply ih

/-- Once an out-of-order occurrence is observed, later actions cannot repair it. -/
inductive OrderStatus where | waiting | seen | violated
  deriving DecidableEq, Repr

instance : Fintype OrderStatus where
  elems := [.waiting, .seen, .violated]
  complete := by intro x; cases x <;> decide

def recordOrder [DecidableEq A] (a b : A) (status : OrderStatus) (action : A) : OrderStatus :=
  match status with
  | .waiting => if action = b then .violated else if action = a then .seen else .waiting
  | other => other

/-- Every occurrence of b in every finite action trace has an earlier a. -/
def precedes [DecidableEq A] (a b : A) :=
  ∀ es, (m.trace es).foldl (recordOrder a b) .waiting ≠ .violated

instance [DecidableEq A] (a b : A) : Decidable (m.precedes a b) := by
  let tracked := m.observe .waiting (recordOrder a b)
  apply decidable_of_iff (tracked.AllReachable (fun st => st.2 ≠ .violated))
  constructor
  · intro h es
    have hr := (tracked.reachable_iff_run _).mpr ⟨es, rfl⟩
    have safe := h _ hr
    change ((m.observe .waiting (recordOrder a b)).runFrom (m.init, .waiting) es).1.2 ≠ _ at safe
    rw [observe_runFrom] at safe
    exact safe
  · intro h st hr
    obtain ⟨es, rfl⟩ := (tracked.reachable_iff_run st).mp hr
    change ((m.observe .waiting (recordOrder a b)).runFrom (m.init, .waiting) es).1.2 ≠ _
    rw [observe_runFrom]
    exact h es

end LeanGoFsm.Machine

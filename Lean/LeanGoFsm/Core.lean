import Std

namespace LeanGoFsm

/-- An explicit finite enumeration. Duplicates do not affect the decisions. -/
class Fintype (α : Type) where
  elems : List α
  complete : ∀ x, x ∈ elems

instance [Fintype S] [Fintype T] : Fintype (S × T) where
  elems := (Fintype.elems (α := S)).flatMap fun s =>
    (Fintype.elems (α := T)).map fun t => (s, t)
  complete := by
    rintro ⟨s, t⟩
    exact List.mem_flatMap.mpr ⟨s, Fintype.complete s,
      List.mem_map.mpr ⟨t, Fintype.complete t, rfl⟩⟩

structure Machine (S E A : Type) [DecidableEq S] [Fintype S] [Fintype E] where
  init : S
  step : S → E → S × List A

namespace Machine
variable [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A)

private def lookup [DecidableEq K] (key : K) (fallback : V) : List (K × V) → V
  | [] => fallback
  | (k, v) :: rest => if key = k then v else lookup key fallback rest

private theorem lookup_map [DecidableEq K] (f : K → V) (key : K) (fallback : V)
    (keys : List K) (h : key ∈ keys) :
    lookup key fallback (keys.map (fun k => (k, f k))) = f key := by
  induction keys with
  | nil => simp at h
  | cons k ks ih =>
    by_cases eq : key = k
    · simp [lookup, eq]
    · simp [lookup, eq, ih (List.mem_cons.mp h |>.resolve_left eq)]

/-- Compile a finite transition function into an ordinary table of concrete rows. -/
def tabulate [DecidableEq E] (initial : S) (next : S → E → S × List A) : Machine S E A :=
  let keys := Fintype.elems (α := S × E)
  let rows := keys.map fun key => (key, next key.1 key.2)
  ⟨initial, fun s e => lookup (s, e) (s, []) rows⟩

theorem tabulate_step [DecidableEq E] (initial : S) (next : S → E → S × List A) (s : S) (e : E) :
    (tabulate initial next).step s e = next s e :=
  lookup_map (fun (key : S × E) => next key.1 key.2) (s, e) (s, []) _ (Fintype.complete _)

inductive Reachable : S → Prop where
  | init : Reachable m.init
  | next {s} : Reachable s → (e : E) → Reachable (m.step s e).1

def runFrom (s : S) : List E → S × List A
  | [] => (s, [])
  | e :: es =>
    let (t, emitted) := m.step s e
    let (last, later) := runFrom t es
    (last, emitted ++ later)

def run := m.runFrom m.init
def trace (es : List E) := (m.run es).2

theorem runFrom_append (s : S) (xs ys : List E) :
    m.runFrom s (xs ++ ys) =
    ((m.runFrom (m.runFrom s xs).1 ys).1,
     (m.runFrom s xs).2 ++ (m.runFrom (m.runFrom s xs).1 ys).2) := by
  induction xs generalizing s with
  | nil => simp [runFrom]
  | cons e es ih => simp [runFrom, ih, List.append_assoc]

theorem reachable_iff_run (s : S) : m.Reachable s ↔ ∃ es, (m.run es).1 = s := by
  constructor
  · intro h
    induction h with
    | init => exact ⟨[], rfl⟩
    | next h e ih =>
      obtain ⟨es, rfl⟩ := ih
      exact ⟨es ++ [e], by simp [run, runFrom_append, runFrom]⟩
  · rintro ⟨es, rfl⟩
    suffices ∀ t, m.Reachable t → m.Reachable (m.runFrom t es).1 from this _ .init
    induction es with
    | nil => exact fun _ h => h
    | cons e es ih => exact fun _ h => ih _ (.next h e)

private def successors (known : List S) : List S :=
  known.flatMap fun s => (Fintype.elems (α := E)).map fun e => (m.step s e).1

/-- Grow the reachable set one new state at a time. Fuel bounds the number of
remaining states so kernel evaluation uses structural recursion on a natural. -/
private def explore (known left : List S)
    (initial : m.init ∈ known)
    (sound : ∀ s ∈ known, m.Reachable s)
    (cover : ∀ s, s ∈ known ∨ s ∈ left) :
    (fuel : Nat) → left.length ≤ fuel → {states : List S // ∀ s, s ∈ states ↔ m.Reachable s}
  | fuel, bound => match h : (m.successors known).find? (fun t => decide (t ∈ left)) with
    | none => ⟨known, fun s => ⟨sound s, by
        intro hr
        induction hr with
        | init => exact initial
        | next _ e ih =>
          apply (cover _).resolve_right
          have hmem : (m.step _ e).1 ∈ m.successors known := List.mem_flatMap.mpr ⟨_, ih,
            List.mem_map.mpr ⟨e, Fintype.complete e, rfl⟩⟩
          simpa using List.find?_eq_none.mp h _ hmem⟩⟩
    | some t => by
      have ht : t ∈ left := by simpa using (List.find?_some (p := fun t => decide (t ∈ left)) h)
      have hr : m.Reachable t := by
        obtain ⟨s, hs, hs'⟩ := List.mem_flatMap.mp (List.mem_of_find?_eq_some h)
        obtain ⟨e, _, he⟩ := List.mem_map.mp hs'
        exact he ▸ (sound s hs).next e
      let rest := left.filter (fun x => decide (x ≠ t))
      have smaller : rest.length < left.length :=
        List.length_filter_lt_length_iff_exists.mpr ⟨t, ht, by simp⟩
      cases fuel with
      | zero => omega
      | succ n =>
        exact explore (t :: known) rest (by simp [initial])
          (by intro s hs; rcases List.mem_cons.mp hs with rfl | old
              exact hr
              exact sound s old)
          (by intro s; by_cases eq : s = t
              · simp [eq]
              · rcases cover s with old | unseen
                · exact .inl (List.mem_cons_of_mem _ old)
                · exact .inr (List.mem_filter.mpr ⟨unseen, by simp [eq]⟩))
          n (by omega)

def reachableStates := m.explore [m.init] Fintype.elems (by simp)
  (by intro s hs; simpa only [List.mem_singleton.mp hs] using (Reachable.init (m := m)))
  (fun s => .inr (Fintype.complete s)) _ (Nat.le_refl _)

def AllReachable (P : S → Prop) := ∀ s, m.Reachable s → P s

instance decideAllReachable (P : S → Prop) [DecidablePred P] :
    Decidable (m.AllReachable P) :=
  decidable_of_iff (∀ s ∈ m.reachableStates.val, P s)
    ⟨fun h s hr => h s ((m.reachableStates.property s).mpr hr),
     fun h s hs => h s ((m.reachableStates.property s).mp hs)⟩

def never_reaches (bad : S → Bool) := m.AllReachable (fun s => bad s = false)

instance (bad : S → Bool) : Decidable (m.never_reaches bad) :=
  m.decideAllReachable _

/-- In a total table, rejecting an event leaves the state unchanged and emits no actions. -/
def transition_forbidden (s : S) (e : E) :=
  m.AllReachable (fun t => t = s → m.step t e = (t, []))

instance [DecidableEq A] (s : S) (e : E) : Decidable (m.transition_forbidden s e) :=
  m.decideAllReachable _

end Machine
end LeanGoFsm

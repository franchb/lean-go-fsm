import LeanGoFsm.Core

namespace LeanGoFsm

instance : Fintype Unit := ⟨[()], by intro x; cases x; simp⟩
instance [Fintype N] : Fintype (Option N) where
  elems := none :: Fintype.elems.map some
  complete x := by cases x <;> simp [Fintype.complete]

/-- One optional remembered child per history slot. Fixed length keeps configurations finite. -/
def History (N : Type) : Nat → Type
  | 0 => Unit
  | n+1 => Option N × History N n

namespace History
instance instDec [DecidableEq N] : (n : Nat) → DecidableEq (History N n)
  | 0 => inferInstanceAs (DecidableEq Unit)
  | n+1 => letI := instDec (N := N) n; inferInstanceAs (DecidableEq (Option N × History N n))

instance instFinite [Fintype N] : (n : Nat) → Fintype (History N n)
  | 0 => inferInstanceAs (Fintype Unit)
  | n+1 => letI := instFinite (N := N) n; inferInstanceAs (Fintype (Option N × History N n))

def empty : (n : Nat) → History N n
  | 0 => ()
  | n+1 => (none, empty n)

def get : {n : Nat} → History N n → Fin n → Option N
  | _+1, h, i => Fin.cases h.1 (get h.2) i

def set : {n : Nat} → History N n → Fin n → N → History N n
  | _+1, h, i, value => Fin.cases (some value, h.2) (fun j => (h.1, set h.2 j value)) i
end History

inductive Destination (N : Type) where
  | direct (node : N)
  | history (node : N)
  deriving DecidableEq, Repr

inductive Transition (N A : Type) where
  | stay (actions : List A)
  | external (target : Destination N) (actions : List A)

/-- Paths list nodes from the outermost state through the leaf. Each node's initial
leaf specifies the result of following its explicit initial children to a leaf. -/
structure Statechart (L N E A : Type) (slots : Nat) where
  initial : L
  path : L → List N
  initialLeaf : N → L
  slot : N → Option (Fin slots)
  entry : N → List A
  exitActions : N → List A
  handle : N → E → Option (Transition N A)

namespace Statechart
variable {L N E A : Type} {k : Nat} [DecidableEq N]

abbrev Config (L N : Type) (slots : Nat) := L × History N slots

/-- All paths sharing a node agree up to that node, every node has an initial
descendant, and nodes traversed during default entry lead to that same leaf. -/
def WellFormed (c : Statechart L N E A k) : Prop :=
  (∀ l, (c.path l).Nodup ∧ c.path l ≠ []) ∧
  (∀ n, n ∈ c.path (c.initialLeaf n)) ∧
  (∀ l n, n ∈ c.path l →
    (c.path l).takeWhile (· != n) = (c.path (c.initialLeaf n)).takeWhile (· != n)) ∧
  (∀ l n, (c.path l).getLast? = some n → c.initialLeaf n = l) ∧
  (∀ n child, child ∈ (c.path (c.initialLeaf n)).dropWhile (· != n) →
    c.initialLeaf child = c.initialLeaf n) ∧
  (∀ n m i, c.slot n = some i → c.slot m = some i → n = m)

def start (c : Statechart L N E A k) : Config L N k × List A :=
  ((c.initial, History.empty k), (c.path c.initial).flatMap c.entry)

private def common : List N → List N → List N
  | x :: xs, y :: ys => if x = y then x :: common xs ys else []
  | _, _ => []

private def remember (c : Statechart L N E A k) : List N → History N k → History N k
  | parent :: child :: rest, h =>
    let next := match c.slot parent with
      | some i => h.set i child
      | none => h
    remember c (child :: rest) next
  | _, h => h

/-- The innermost explicit handler, including a handler that stays and emits nothing. -/
def selectHandler (c : Statechart L N E A k) (leaf : L) (e : E) : Option (N × Transition N A) :=
  (c.path leaf).reverse.findSome? (fun n => (c.handle n e).map (n, ·))

/-- Consume one external event. An external transition retains only the common
strict ancestors of the declaring source and target nodes, even on re-entry. -/
def step (c : Statechart L N E A k) (s : Config L N k) (e : E) : Config L N k × List A := Id.run do
  let some (source, rule) := c.selectHandler s.1 e
    | return (s, [])
  match rule with
  | .stay actions => return (s, actions)
  | .external target actions =>
    let old := c.path s.1
    let node := match target with | .direct n | .history n => n
    let retained := common (old.takeWhile (· != source)) ((c.path (c.initialLeaf node)).takeWhile (· != node))
    let exited := old.drop retained.length
    let memory := remember c exited s.2
    let leaf := match target with
      | .direct n => c.initialLeaf n
      | .history n => c.initialLeaf (((c.slot n).bind (fun i => memory.get i)).getD n)
    let entered := (c.path leaf).drop retained.length
    return ((leaf, memory), exited.reverse.flatMap c.exitActions ++ actions ++ entered.flatMap c.entry)

def runFrom (c : Statechart L N E A k) (s : Config L N k) : List E → Config L N k × List A
  | [] => (s, [])
  | e :: es =>
    let (t, a) := c.step s e
    let (u, b) := c.runFrom t es
    (u, a ++ b)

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

variable [DecidableEq L] [Fintype L] [Fintype N] [DecidableEq E] [Fintype E]

/-- Materialize an ordinary flat transition table, including history in each key. -/
def flatten (c : Statechart L N E A k) : Machine (Config L N k) E A :=
  let keys := Fintype.elems (α := Config L N k × E)
  let rows := keys.map fun key => (key, c.step key.1 key.2)
  ⟨c.start.1, fun s e => lookup (s, e) (s, []) rows⟩

theorem flatten_step (c : Statechart L N E A k) (s : Config L N k) (e : E) :
    c.flatten.step s e = c.step s e :=
  lookup_map (fun (key : Config L N k × E) => c.step key.1 key.2)
    (s, e) (s, []) _ (Fintype.complete _)

theorem flatten_runFrom (c : Statechart L N E A k) (s : Config L N k) (es : List E) :
    c.flatten.runFrom s es = c.runFrom s es := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih => simp [Machine.runFrom, runFrom, flatten_step, ih]

/-- The flat run including initial entry actions has the same final configuration
and complete ordered trace as starting and running the statechart. -/
theorem flatten_trace (c : Statechart L N E A k) (es : List E) :
    (c.flatten.run es).1 = (c.runFrom c.start.1 es).1 ∧
    c.start.2 ++ c.flatten.trace es = c.start.2 ++ (c.runFrom c.start.1 es).2 := by
  change (c.flatten.runFrom c.start.1 es).1 = _ ∧
    c.start.2 ++ (c.flatten.runFrom c.start.1 es).2 = _
  rw [flatten_runFrom]
  exact ⟨rfl, rfl⟩

end Statechart
end LeanGoFsm

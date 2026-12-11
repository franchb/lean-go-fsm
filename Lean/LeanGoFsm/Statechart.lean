import LeanGoFsm.Core

namespace LeanGoFsm

instance : Fintype Unit := ⟨[()], by intro x; cases x; simp⟩
instance [Fintype N] : Fintype (Option N) where
  elems := none :: Fintype.elems.map some
  complete x := by cases x <;> simp [Fintype.complete]

/-- One optional remembered node per history slot. Fixed length keeps configurations finite. -/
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

@[simp] theorem get_set {n : Nat} (h : History N n) (i : Fin n) (v : N) :
    (h.set i v).get i = some v := by
  induction n with
  | zero => exact Fin.elim0 i
  | succ n ih => cases i using Fin.cases <;> first | rfl | exact ih ..

@[simp] theorem get_empty {n : Nat} (i : Fin n) : (empty (N := N) n).get i = none := by
  induction n with
  | zero => exact Fin.elim0 i
  | succ n ih => cases i using Fin.cases <;> first | rfl | exact ih ..

theorem get_set_ne {n : Nat} (h : History N n) (i j : Fin n) (v : N) (ne : i ≠ j) :
    (h.set i v).get j = h.get j := by
  induction n with
  | zero => exact Fin.elim0 i
  | succ n ih =>
    cases i using Fin.cases <;> cases j using Fin.cases <;>
      first | exact (ne rfl).elim | rfl | exact ih _ _ _ (fun eq => ne (congrArg Fin.succ eq))
end History

inductive HistoryDepth where
  | shallow
  | deep
  deriving DecidableEq, Repr

inductive Destination (N : Type) where
  | direct (node : N)
  | history (node : N)
  deriving DecidableEq, Repr

inductive Transition (N A : Type) where
  | stay (actions : List A)
  | external (target : Destination N) (actions : List A)
  /-- Retain the declaring source for a proper descendant. Other direct targets
  use the external transition domain, as in SCXML. -/
  | internal (target : N) (actions : List A)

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
  /-- Shallow slots save a direct child. Deep slots save the active leaf node. -/
  historyDepth : Fin slots → HistoryDepth := fun _ => .shallow
  /-- On cold history entry, a slot owner may select a leaf on its own subtree. -/
  historyDefault : (owner : N) → Option { leaf : L // owner ∈ path leaf } := fun _ => none
  /-- Optional fallback declarations for external events. Their guards are evaluated
  only when every exact declaration on the active path declines the event. -/
  wildcard : Option (N → E → Option (Transition N A)) := none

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

private def remember (c : Statechart L N E A k) (tip : N) : List N → History N k → History N k
  | parent :: child :: rest, h =>
    let next := match c.slot parent with
      | some i => h.set i (match c.historyDepth i with
        | .shallow => child
        | .deep => tip)
      | none => h
    remember c tip (child :: rest) next
  | _, h => h

/-- Save each exiting composite's configured history before resolving the destination. -/
def recordExit (c : Statechart L N E A k) (exited : List N) (memory : History N k) : History N k :=
  match exited.getLast? with
  | none => memory
  | some tip => remember c tip exited memory

/-- Search one family of eligible declarations from the leaf toward the root. -/
def nearestRule (c : Statechart L N E A k) (leaf : L) (e : E)
    (declarations : N → E → Option (Transition N A)) : Option (N × Transition N A) :=
  (c.path leaf).reverse.findSome? (fun n => (declarations n e).map (n, ·))

/-- An exact rule anywhere on the active path wins, including a silent stay.
Only a complete miss starts the leaf-first search of wildcard declarations. -/
def selectHandler (c : Statechart L N E A k) (leaf : L) (e : E) : Option (N × Transition N A) :=
  (c.nearestRule leaf e c.handle).orElse fun _ => c.wildcard.bind (c.nearestRule leaf e)

omit [DecidableEq N] in
private theorem nearest_on_path (c : Statechart L N E A k) {leaf : L} {e : E} {decl} {source rule}
    (chosen : c.nearestRule leaf e decl = some (source, rule)) : source ∈ c.path leaf := by
  obtain ⟨node, hn, found⟩ := List.exists_of_findSome?_eq_some chosen
  obtain ⟨_, _, eq⟩ := Option.map_eq_some_iff.mp found
  have same : node = source := congrArg Prod.fst eq
  exact same ▸ List.mem_reverse.mp hn

omit [DecidableEq N] in
private theorem selected_on_path (c : Statechart L N E A k) {leaf : L} {e : E} {source rule}
    (chosen : c.selectHandler leaf e = some (source, rule)) : source ∈ c.path leaf := by
  cases h : c.nearestRule leaf e c.handle with
  | some pair =>
    have eq : pair = (source, rule) := by simpa [selectHandler, h] using chosen
    exact c.nearest_on_path (eq ▸ h)
  | none =>
    cases w : c.wildcard with
    | none => simp [selectHandler, h, w] at chosen
    | some fallback => exact c.nearest_on_path (by simpa [selectHandler, h, w] using chosen :
          c.nearestRule leaf e fallback = some (source, rule))

/-- Resolve a history slot after exits have updated memory. Only an empty slot
uses the declared fallback. A node without a slot takes its ordinary entry. -/
def historyLeaf (c : Statechart L N E A k) (owner : N) (memory : History N k) : L :=
  match c.slot owner with
  | none => c.initialLeaf owner
  | some i =>
    match memory.get i with
    | some saved => c.initialLeaf saved
    | none => ((c.historyDefault owner).map Subtype.val).getD (c.initialLeaf owner)

/-- Execute an external or internal move with a destination-specific entry function. -/
def moveWithEntry (c : Statechart L N E A k) (s : Config L N k) (source : N)
    (target : Destination N) (actions : List A) (internal : Bool)
    (enter : Destination N → L → Nat → List A) : Config L N k × List A :=
  let old := c.path s.1
  let node := match target with | .direct n | .history n => n
  let sourceAncestors := old.takeWhile (· != source)
  let targetAncestors := (c.path (c.initialLeaf node)).takeWhile (· != node)
  let keep := if internal && targetAncestors.contains source then sourceAncestors.length + 1
              else (common sourceAncestors targetAncestors).length
  let exited := old.drop keep
  let memory := c.recordExit exited s.2
  let leaf := match target with
    | .direct n => c.initialLeaf n
    | .history n => c.historyLeaf n memory
  ((leaf, memory), exited.reverse.flatMap c.exitActions ++ actions ++ enter target leaf keep)

/-- Apply the selected rule using the entry semantics for its destination, resolved leaf and
number of retained ancestors. Exit order, transition actions and history are shared. -/
def applyRuleWithEntry (c : Statechart L N E A k) (enter : Destination N → L → Nat → List A)
    (s : Config L N k) (source : N) :
    Transition N A → Config L N k × List A
  | .stay actions => (s, actions)
  | .external target actions => c.moveWithEntry s source target actions false enter
  | .internal target actions => c.moveWithEntry s source (.direct target) actions true enter

/-- Apply a selected rule at its declaring source, including lifecycle and history. -/
def applyRule (c : Statechart L N E A k) :=
  c.applyRuleWithEntry (fun _ leaf keep => ((c.path leaf).drop keep).flatMap c.entry)

/-- Dispatch at the innermost handler, taking at most one transition. -/
def step (c : Statechart L N E A k) (s : Config L N k) (e : E) : Config L N k × List A :=
  match c.selectHandler s.1 e with
  | none => (s, [])
  | some (source, rule) => c.applyRule s source rule

omit [DecidableEq N] in
private theorem remember_preserves (c : Statechart L N E A k) (tip : N) (i : Fin k)
    (nodes : List N) (memory : History N k) (away : ∀ n ∈ nodes, c.slot n ≠ some i) :
    (remember c tip nodes memory).get i = memory.get i := by
  match nodes with
  | [] | [_] => rfl
  | parent :: child :: rest =>
    simp only [remember]
    rw [remember_preserves c tip i (child :: rest) _ (fun n hn => away n (.tail _ hn))]
    cases hs : c.slot parent with
    | none => rfl
    | some j =>
      exact History.get_set_ne _ _ _ _ (fun eq => away parent (.head _) (hs.trans (congrArg some eq)))

private theorem remember_deep (c : Statechart L N E A k) (wf : c.WellFormed)
    (owner tip : N) (i : Fin k) (slot : c.slot owner = some i) (deep : c.historyDepth i = .deep)
    (nodes : List N) (memory : History N k) (distinct : nodes.Nodup) (exits : owner ∈ nodes.dropLast) :
    (remember c tip nodes memory).get i = some tip := by
  match nodes with
  | [] | [_] => simp at exits
  | parent :: child :: rest =>
    obtain ⟨absent, tail⟩ := List.nodup_cons.mp distinct
    by_cases same : parent = owner
    · subst parent
      simp only [remember, slot, deep]
      rw [remember_preserves c tip i (child :: rest)]
      · exact History.get_set ..
      · intro n member other
        exact absent (wf.2.2.2.2.2 n owner i other slot ▸ member)
    · simp only [remember]
      apply remember_deep c wf owner tip i slot deep (child :: rest) _ tail
      exact (List.mem_cons.mp exits).resolve_left (Ne.symm same)

/-- On exit a deep slot stores the terminal node of the path, regardless of the
previous slot value. Well-formed paths identify that node with the active leaf. -/
theorem recordExit_deep (c : Statechart L N E A k) (wf : c.WellFormed) (owner : N) (i : Fin k)
    (slot : c.slot owner = some i) (deep : c.historyDepth i = .deep)
    (exited : List N) (memory : History N k) (distinct : exited.Nodup)
    (exits : owner ∈ exited.dropLast) (last : exited.getLast? = some tip) :
    (c.recordExit exited memory).get i = some tip := by
  simpa [recordExit, last] using remember_deep c wf owner tip i slot deep exited memory distinct exits

omit [DecidableEq N] in
/-- Only slots belonging to the exited path can change. -/
theorem recordExit_preserves (c : Statechart L N E A k) (i : Fin k) (exited : List N)
    (memory : History N k) (away : ∀ n ∈ exited, c.slot n ≠ some i) :
    (c.recordExit exited memory).get i = memory.get i := by
  unfold recordExit
  split
  · rfl
  · exact remember_preserves c _ i exited memory away

/-- Slot resolution reads the memory from this step, including newly recorded exits. -/
theorem history_target (c : Statechart L N E A k) (s : Config L N k) (e : E)
    (selected : c.selectHandler s.1 e = some (source, .external (.history target) actions)) :
    (c.step s e).1.1 = c.historyLeaf target (c.step s e).1.2 := by
  simp [step, selected, applyRule, applyRuleWithEntry, moveWithEntry]

theorem history_target_first_use (c : Statechart L N E A k) (s : Config L N k) (e : E)
    (selected : c.selectHandler s.1 e = some (source, .external (.history target) actions))
    (slot : c.slot target = some i) (empty : (c.step s e).1.2.get i = none) :
    (c.step s e).1.1 = ((c.historyDefault target).map Subtype.val).getD (c.initialLeaf target) := by
  rw [c.history_target s e selected]
  simp only [historyLeaf, slot, empty]

theorem history_target_populated (c : Statechart L N E A k) (s : Config L N k) (e : E)
    (selected : c.selectHandler s.1 e = some (source, .external (.history target) actions))
    (slot : c.slot target = some i) (saved : (c.step s e).1.2.get i = some child) :
    (c.step s e).1.1 = c.initialLeaf child := by
  rw [c.history_target s e selected]
  simp only [historyLeaf, slot, saved]

theorem history_target_saved_leaf (c : Statechart L N E A k) (wf : c.WellFormed)
    (s : Config L N k) (e : E) (leaf : L)
    (selected : c.selectHandler s.1 e = some (source, .external (.history target) actions))
    (slot : c.slot target = some i) (last : (c.path leaf).getLast? = some tip)
    (saved : (c.step s e).1.2.get i = some tip) :
    (c.step s e).1.1 = leaf := by
  rw [c.history_target_populated s e selected slot saved]
  exact wf.2.2.2.1 leaf tip last

private theorem path_through {n : N} {path : List N} (active : n ∈ path) :
    ∃ below, path = path.takeWhile (· != n) ++ n :: below := by
  induction path with
  | nil => simp at active
  | cons head rest ih =>
    by_cases eq : head = n
    · subst head; exact ⟨rest, by simp⟩
    · obtain ⟨below, split⟩ := ih ((List.mem_cons.mp active).resolve_left (Ne.symm eq))
      exact ⟨below, by simpa [eq] using congrArg (head :: ·) split⟩

/-- A proper internal target retains every ancestor through the handler's source.
Only the two suffixes contribute lifecycle actions, and the source's own history
slot survives even when nested composite slots are updated. -/
theorem internal_descendant (c : Statechart L N E A k) (wf : c.WellFormed)
    (s : Config L N k) (e : E) (source target : N) (actions : List A)
    (selected : c.selectHandler s.1 e = some (source, .internal target actions))
    (proper : source ∈ (c.path (c.initialLeaf target)).takeWhile (· != target)) :
    ∃ above exited entered,
      c.path s.1 = above ++ source :: exited ∧
      c.path (c.initialLeaf target) = above ++ source :: entered ∧
      (c.step s e).1.1 = c.initialLeaf target ∧
      (c.step s e).2 = exited.reverse.flatMap c.exitActions ++ actions ++ entered.flatMap c.entry ∧
      ∀ i, c.slot source = some i → (c.step s e).1.2.get i = s.2.get i := by
  have active := c.selected_on_path selected
  have inside := (List.takeWhile_sublist _).subset proper
  obtain ⟨exited, old⟩ := path_through active
  obtain ⟨entered, new⟩ := path_through inside
  let above := (c.path s.1).takeWhile (· != source)
  have shared := (wf.2.2.1 _ _ inside).trans (wf.2.2.1 _ _ active).symm
  rw [shared] at new
  have suffix {p tail : List N} (h : p = above ++ source :: tail) :
      p.drop (above.length + 1) = tail := by rw [h, List.drop_length_add_append]; rfl
  have result : c.step s e = ((c.initialLeaf target, c.recordExit exited s.2),
      exited.reverse.flatMap c.exitActions ++ actions ++ entered.flatMap c.entry) := by
    simp [step, selected, applyRule, applyRuleWithEntry, moveWithEntry, proper, above] at suffix ⊢
    simp [suffix old, suffix new]
  refine ⟨above, exited, entered, old, new, ?_, ?_, ?_⟩
  · rw [result]
  · rw [result]
  · intro i slot
    rw [result]
    apply recordExit_preserves
    intro n member same
    have distinct := (wf.1 s.1).1
    rw [old] at distinct
    have absent := (List.nodup_cons.mp (List.nodup_append.mp distinct).2.1).1
    exact absent (wf.2.2.2.2.2 n source i same slot ▸ member)

def runFrom (c : Statechart L N E A k) (s : Config L N k) : List E → Config L N k × List A
  | [] => (s, [])
  | e :: es =>
    let (t, a) := c.step s e
    let (u, b) := c.runFrom t es
    (u, a ++ b)

variable [DecidableEq L] [Fintype L] [Fintype N] [DecidableEq E] [Fintype E]

/-- Materialize an ordinary flat transition table, including history in each key. -/
def flatten (c : Statechart L N E A k) : Machine (Config L N k) E A :=
  Machine.tabulate c.start.1 c.step

theorem flatten_step (c : Statechart L N E A k) (s : Config L N k) (e : E) :
    c.flatten.step s e = c.step s e :=
  Machine.tabulate_step ..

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

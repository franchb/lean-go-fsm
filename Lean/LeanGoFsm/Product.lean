import LeanGoFsm.Core

namespace LeanGoFsm

instance [Fintype α] [Fintype β] : Fintype (α ⊕ β) where
  elems := (Fintype.elems (α := α)).map Sum.inl ++ (Fintype.elems (α := β)).map Sum.inr
  complete := by
    intro x
    cases x with
    | inl a => exact List.mem_append_left _ (List.mem_map.mpr ⟨a, Fintype.complete a, rfl⟩)
    | inr b => exact List.mem_append_right _ (List.mem_map.mpr ⟨b, Fintype.complete b, rfl⟩)

private theorem discard (xs : List α) : xs.filterMap (fun _ => (none : Option β)) = [] := by
  induction xs <;> simp [*]

namespace Machine
variable [DecidableEq S] [Fintype S] [Fintype E] [DecidableEq T] [Fintype T] [Fintype F]
variable (left : Machine S E A) (right : Machine T F B)

/-- Route one tagged event to its owner and tag the emitted actions in order. -/
def product : Machine (S × T) (E ⊕ F) (A ⊕ B) where
  init := (left.init, right.init)
  step s e := match e with
    | .inl x => let (t, out) := left.step s.1 x; ((t, s.2), out.map Sum.inl)
    | .inr y => let (t, out) := right.step s.2 y; ((s.1, t), out.map Sum.inr)

/-- Projecting a run from any pair recovers the left machine's state and action trace. -/
theorem product_runFrom_left (s : S × T) (es : List (E ⊕ F)) :
    let result := (left.product right).runFrom s es
    (result.1.1, result.2.filterMap Sum.getLeft?) = left.runFrom s.1 (es.filterMap Sum.getLeft?) := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    cases e with
    | inl x =>
      simpa [product, runFrom, List.filterMap_cons, List.filterMap_map, Function.comp_def, Sum.getLeft?] using
        congrArg (fun (r : S × List A) => (r.1, (left.step s.1 x).2 ++ r.2)) (ih ((left.step s.1 x).1, s.2))
    | inr y =>
      simpa [product, runFrom, discard, List.filterMap_cons, List.filterMap_map, Function.comp_def, Sum.getLeft?] using
        ih (s.1, (right.step s.2 y).1)

/-- Projecting a run from any pair recovers the right machine's state and action trace. -/
theorem product_runFrom_right (s : S × T) (es : List (E ⊕ F)) :
    let result := (left.product right).runFrom s es
    (result.1.2, result.2.filterMap Sum.getRight?) = right.runFrom s.2 (es.filterMap Sum.getRight?) := by
  induction es generalizing s with
  | nil => rfl
  | cons e es ih =>
    cases e with
    | inl x =>
      simpa [product, runFrom, discard, List.filterMap_cons, List.filterMap_map, Function.comp_def, Sum.getRight?] using
        ih ((left.step s.1 x).1, s.2)
    | inr y =>
      simpa [product, runFrom, List.filterMap_cons, List.filterMap_map, Function.comp_def, Sum.getRight?] using
        congrArg (fun (r : T × List B) => (r.1, (right.step s.2 y).2 ++ r.2)) (ih (s.1, (right.step s.2 y).1))

variable [Fintype I] (toLeft : I → E) (toRight : I → F)

/-- One observation drives both machines from the saved pair. Emit all left
actions, then all right actions, before exposing the new pair. -/
def syncProduct : Machine (S × T) I (A ⊕ B) where
  init := (left.init, right.init)
  step s i :=
    let (l, la) := left.step s.1 (toLeft i)
    let (r, ra) := right.step s.2 (toRight i)
    ((l, r), la.map Sum.inl ++ ra.map Sum.inr)

theorem syncProduct_runFrom_left (s : S × T) (inputs : List I) :
    let result := (left.syncProduct right toLeft toRight).runFrom s inputs
    (result.1.1, result.2.filterMap Sum.getLeft?) = left.runFrom s.1 (inputs.map toLeft) := by
  induction inputs generalizing s with
  | nil => rfl
  | cons i is ih =>
    let l := left.step s.1 (toLeft i)
    let r := right.step s.2 (toRight i)
    simpa [syncProduct, runFrom, List.filterMap_map, Function.comp_def, Sum.getLeft?, discard, l, r] using
      congrArg (fun (rest : S × List A) => (rest.1, l.2 ++ rest.2)) (ih (l.1, r.1))

theorem syncProduct_runFrom_right (s : S × T) (inputs : List I) :
    let result := (left.syncProduct right toLeft toRight).runFrom s inputs
    (result.1.2, result.2.filterMap Sum.getRight?) = right.runFrom s.2 (inputs.map toRight) := by
  induction inputs generalizing s with
  | nil => rfl
  | cons i is ih =>
    let l := left.step s.1 (toLeft i)
    let r := right.step s.2 (toRight i)
    simpa [syncProduct, runFrom, List.filterMap_map, Function.comp_def, Sum.getRight?, discard, l, r] using
      congrArg (fun (rest : T × List B) => (rest.1, r.2 ++ rest.2)) (ih (l.1, r.1))

end Machine
end LeanGoFsm

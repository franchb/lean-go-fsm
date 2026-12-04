import LeanGoFsm.OnChange
import LeanGoFsm.Product
import LeanGoFsm.Specialize

namespace LeanGoFsm.Machine

/-- An explicit handler may stay in place without emitting anything. Omitting a
row from a specialized table is sound only when the underlying step stutters. -/
structure Handlers [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A) where
  enabled : S → E → Bool
  disabled_step : ∀ s e, enabled s e = false → m.step s e = (s, [])

variable [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A)

/-- Observing a predicate inherits the base machine's explicit handlers. -/
def Handlers.onChange {m : Machine S E A} (h : Handlers m) (p : S → Bool) : Handlers (m.onChange p) where
  enabled := h.enabled
  disabled_step s e disabled := by simp [Machine.onChange, h.disabled_step s e disabled]

/-- Enumerate the enabled rows of a finite machine using its public constructor names. -/
def toFlatTable [DecidableEq E] [Fintype A] [DecidableEq A]
    (h : Handlers m) (stateName : S → String) (eventName : E → String)
    (actionName : A → String) : FlatTable := Id.run do
  let states := (Fintype.elems (α := S)).eraseDups
  let events := (Fintype.elems (α := E)).eraseDups
  let actions := (Fintype.elems (α := A)).eraseDups
  let rows := states.flatMap fun s => events.filterMap fun e => Id.run do
    unless h.enabled s e do return none
    let (t, out) := m.step s e
    return some ⟨stateName s, eventName e, stateName t, out.map actionName⟩
  return ⟨states.map stateName, events.map eventName, actions.map actionName,
    stateName m.init, [], rows⟩

variable [DecidableEq T] [Fintype T] [Fintype F]
variable (left : Machine S E A) (right : Machine T F B)

/-- Route a product event to the same component for inspection and execution. -/
def productHandlers (lh : Handlers left) (rh : Handlers right) : Handlers (left.product right) where
  enabled s e := e.elim (lh.enabled s.1) (rh.enabled s.2)
  disabled_step s e disabled := by
    cases e with
    | inl x => simp [product, lh.disabled_step s.1 x disabled]
    | inr y => simp [product, rh.disabled_step s.2 y disabled]

/-- A shared observation is enabled when either component has an explicit handler. -/
def syncProductHandlers [Fintype I] (toLeft : I → E) (toRight : I → F)
    (lh : Handlers left) (rh : Handlers right) : Handlers (left.syncProduct right toLeft toRight) where
  enabled s i := lh.enabled s.1 (toLeft i) || rh.enabled s.2 (toRight i)
  disabled_step s i disabled := by
    have ⟨hl, hr⟩ := Bool.or_eq_false_iff.mp disabled
    simp [syncProduct, lh.disabled_step _ _ hl, rh.disabled_step _ _ hr]

/-- Build the Cartesian product table for specialize_fsm. -/
def productTable [DecidableEq E] [DecidableEq F] [Fintype A] [Fintype B]
    [DecidableEq A] [DecidableEq B] (lh : Handlers left) (rh : Handlers right)
    (stateName : S × T → String) (eventName : E ⊕ F → String)
    (actionName : A ⊕ B → String) : FlatTable :=
  (left.product right).toFlatTable (left.productHandlers right lh rh) stateName eventName actionName

end LeanGoFsm.Machine

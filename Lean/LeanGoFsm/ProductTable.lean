import LeanGoFsm.Product
import LeanGoFsm.Specialize

namespace LeanGoFsm.Machine

/-- An explicit handler may stay in place without emitting anything. Omitting a
row from a specialized table is sound only when the underlying step stutters. -/
structure Handlers [DecidableEq S] [Fintype S] [Fintype E] (m : Machine S E A) where
  enabled : S → E → Bool
  disabled_step : ∀ s e, enabled s e = false → m.step s e = (s, [])

variable [DecidableEq S] [Fintype S] [Fintype E] [Fintype A]
variable [DecidableEq T] [Fintype T] [Fintype F] [Fintype B]
variable (left : Machine S E A) (right : Machine T F B)

/-- Build the Cartesian product table for specialize_fsm. Use explicit stable
names for pair configurations, routed events and tagged outputs. Neither
component needs to know the other's state or constructor names. -/
def productTable [DecidableEq E] [DecidableEq F] [DecidableEq A] [DecidableEq B]
    (lh : Handlers left) (rh : Handlers right)
    (stateName : S × T → String) (eventName : E ⊕ F → String)
    (actionName : A ⊕ B → String) : FlatTable := Id.run do
  let m := left.product right
  let states := (Fintype.elems (α := S × T)).eraseDups
  let events := (Fintype.elems (α := E ⊕ F)).eraseDups
  let actions := (Fintype.elems (α := A ⊕ B)).eraseDups
  let rows := states.flatMap fun s => events.filterMap fun e => Id.run do
    unless e.elim (lh.enabled s.1) (rh.enabled s.2) do return none
    let (t, out) := m.step s e
    return some ⟨stateName s, eventName e, stateName t, out.map actionName⟩
  return ⟨states.map stateName, events.map eventName, actions.map actionName,
    stateName m.init, [], rows⟩

end LeanGoFsm.Machine

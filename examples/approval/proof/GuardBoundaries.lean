import Approval

namespace GuardBoundaries

/-- Bounded neighbors of every literal plus both domain edges. Order and
duplicate removal in the Go helper do not change membership. -/
def points (top : Nat) : List Nat → List Nat
  | [] => [0,top]
  | c :: rest => c :: (c-1) :: min (c+1) top :: points top rest

def same (x y c : Nat) := (x < c ↔ y < c) ∧ (x = c ↔ y = c)

inductive Op where | lt | le | eq | ne | ge | gt

def test (x c : Nat) : Op → Bool
  | .lt => decide (x < c)
  | .le => decide (x ≤ c)
  | .eq => decide (x = c)
  | .ne => decide (x ≠ c)
  | .ge => decide (x ≥ c)
  | .gt => decide (x > c)

namespace Contract

/-- Each input has a representative in the same comparison partition. -/
def coverage : Prop := ∀ top cs x, x ≤ top →
  ∃ y ∈ points top cs, y ≤ x ∧ ∀ c ∈ cs, same x y c

/-- Each of the six supported comparisons gives the same Boolean decision. -/
def classification : Prop := ∀ x y c, same x y c → ∀ op, test x c op = test y c op

/-- No candidate can wrap past the bound when all literals fit the domain. -/
def rangeSafe : Prop := ∀ top (cs : List Nat), (∀ c ∈ cs, c ≤ top) →
  ∀ y ∈ points top cs, y ≤ top
/-- One representative preserves all comparison bits simultaneously,
including thresholds used only by nested selector branches. -/
def vector : Prop := ∀ top (guards : List (Nat × Op)) x, x ≤ top →
  ∃ y ∈ points top (guards.map Prod.fst),
    guards.map (fun g => test x g.1 g.2) = guards.map (fun g => test y g.1 g.2)

end Contract

end GuardBoundaries

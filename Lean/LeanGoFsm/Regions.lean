import Std

namespace LeanGoFsm.Regions

/-- Walk a declared priority (highest first). After accepting a transition, exclude
any remaining candidate which would exit one of the same nodes. -/
def select [DecidableEq N] (exits : T → List N) : List T → (T → Bool) → List T
  | [], _ => []
  | t :: rest, enabled =>
    if enabled t then
      t :: select exits rest (fun u => enabled u && (exits u).all (fun n => !(exits t).contains n))
    else select exits rest enabled

private theorem selected_enabled [DecidableEq N] (exits : T → List N)
    (priority : List T) (enabled : T → Bool) : ∀ t ∈ select exits priority enabled, enabled t = true := by
  induction priority generalizing enabled with
  | nil => simp [select]
  | cons x rest ih =>
    intro t h
    simp only [select] at h
    split at h
    · rcases List.mem_cons.mp h with rfl | ht
      · assumption
      · exact (Bool.and_eq_true_iff.mp (ih _ t ht)).1
    · exact ih _ t h

theorem selected_disjoint [DecidableEq N] (exits : T → List N)
    (priority : List T) (enabled : T → Bool) :
    (select exits priority enabled).Pairwise (fun t u => ∀ n ∈ exits u, n ∉ exits t) := by
  induction priority generalizing enabled with
  | nil => simp [select]
  | cons t rest ih =>
    simp only [select]
    split
    · apply List.pairwise_cons.mpr
      refine ⟨?_, ih _⟩
      intro u hu
      have allowed := (Bool.and_eq_true_iff.mp (selected_enabled exits rest _ u hu)).2
      simpa using allowed
    · exact ih _

/-- Discovery order is independent of priority. The winning list is in priority order. -/
def resolve [DecidableEq N] [DecidableEq T] (exits : T → List N)
    (priority candidates : List T) : List T :=
  select exits priority candidates.contains

theorem resolve_perm [DecidableEq N] [DecidableEq T] (exits : T → List N)
    (priority : List T) {xs ys : List T} (h : xs.Perm ys) :
    resolve exits priority xs = resolve exits priority ys := by
  unfold resolve
  congr 1
  funext t
  apply Bool.eq_iff_iff.mpr
  simpa using (h.mem_iff (a := t))

end LeanGoFsm.Regions

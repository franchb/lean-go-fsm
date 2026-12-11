import LeanGoFsm.Deferral

namespace ScopedDeferral
open LeanGoFsm.Deferral

structure Policy (S E A K : Type) extends LeanGoFsm.Deferral.Policy S E A where
  activation : S → Option K

variable {S E A K : Type} [DecidableEq K] (p : Policy S E A K)

/-- The queue belongs to the activation in the pre-step state. A different
activation stops replay even when it entered a leaf that handles the command. -/
def guarded (owner : Option K) : LeanGoFsm.Deferral.Policy S E A :=
  {p.toPolicy with holding := fun s => p.activation s != owner || p.holding s}

structure Result (S E A : Type) where
  snapshot : Snapshot S E
  delivered : List (Delivery E A)
  discarded : List (Command E)

def finish (owner : Option K) (id : Nat) (b : Batch S E A) : Result S E A :=
  if p.activation b.state = owner then ⟨⟨b.state, id, b.pending⟩, b.deliveries, []⟩
  else ⟨⟨b.state, id, []⟩, b.deliveries, b.pending⟩

def drain (owner : Option K) (next : S) (id : Nat) (q : List (Command E)) :=
  finish p owner id (release (guarded p owner) next q)

def dispatch (s : Snapshot S E) (e : E) : Option (Result S E A) :=
  let id := s.lastID + 1
  if p.holding s.state && p.deferrable e then
    if s.pending.length < p.capacity then some ⟨⟨s.state, id, s.pending ++ [⟨id, e⟩]⟩, [], []⟩
    else none
  else
    let (next, actions) := p.step s.state e
    let r := drain p (p.activation s.state) next id s.pending
    some {r with delivered := ⟨⟨id, e⟩, actions⟩ :: r.delivered}

/-- A persisted nonempty FIFO carries the activation that admitted it. -/
structure Saved (S E K : Type) where
  snapshot : Snapshot S E
  queueOwner : Option K

def save (s : Snapshot S E) : Saved S E K :=
  ⟨s, if s.pending.isEmpty then none else p.activation s.state⟩

def restore (saved : Saved S E K) : Option (Snapshot S E) :=
  if saved.queueOwner = (save p saved.snapshot).queueOwner then some saved.snapshot else none

inductive Execution (p : Policy S E A K) : Snapshot S E → List (Delivery E A) → List (Command E) → Prop where
  | start (s : S) : Execution p ⟨s, 0, []⟩ [] []
  | accepted (h : Execution p s ds xs) (ok : dispatch p s e = some r) :
      Execution p r.snapshot (ds ++ r.delivered) (xs ++ r.discarded)
  | rejected (h : Execution p s ds xs) (full : dispatch p s e = none) : Execution p s ds xs
  | restarted (h : Execution p s ds xs) (ok : restore p (save p s) = some next) :
      Execution p next ds xs

def ids (q : List (Command E)) := q.map Command.id
def deliveryIDs (ds : List (Delivery E A)) := ids (ds.map Delivery.command)

theorem restored (s : Snapshot S E) : restore p (save p s) = some s := by simp [restore, save]

theorem fifo (owner : Option K) (s : S) (id : Nat) (q : List (Command E)) :
    let r := drain p owner s id q
    r.delivered.map Delivery.command ++ r.snapshot.pending ++ r.discarded = q := by
  have h := release_fifo (guarded p owner) s q
  unfold drain finish
  split <;> simpa using h

theorem retired (owner : Option K) (s : S) (id : Nat) (q : List (Command E))
    (left : p.activation s ≠ owner) :
    drain p owner s id q = ⟨⟨s, id, []⟩, [], q⟩ := by
  have stop : (guarded p owner).holding s = true := by simp [guarded, left]
  simp [drain, release_while_holding _ _ stop, finish, left]

private theorem drain_id (owner : Option K) (s : S) (id : Nat) (q : List (Command E)) :
    (drain p owner s id q).snapshot.lastID = id := by unfold drain finish; split <;> rfl

private theorem counted (owner : Option K) (s : S) (last id : Nat) (q : List (Command E)) :
    let r := drain p owner s last q
    (deliveryIDs r.delivered).count id + (ids r.snapshot.pending).count id +
      (ids r.discarded).count id = (ids q).count id := by
  have h := congrArg (fun cs => (ids cs).count id) (fifo p owner s last q)
  simpa [ids, deliveryIDs, List.count_append, Nat.add_assoc] using h

private theorem admission {s : Snapshot S E} {e : E} {r : Result S E A}
    (ok : dispatch p s e = some r) (id : Nat) :
    r.snapshot.lastID = s.lastID + 1 ∧
    (deliveryIDs r.delivered).count id + (ids r.snapshot.pending).count id + (ids r.discarded).count id =
      (ids s.pending).count id + (if s.lastID + 1 = id then 1 else 0) := by
  unfold dispatch at ok
  split at ok
  · split at ok
    · cases ok
      by_cases same : s.lastID + 1 = id <;> simp [ids, deliveryIDs, List.count_append, same]
    · contradiction
  · cases ok
    refine ⟨drain_id .., ?_⟩
    have h := counted p (p.activation s.state) (p.step s.state e).1 (s.lastID + 1) id s.pending
    let b := drain p (p.activation s.state) (p.step s.state e).1 (s.lastID + 1) s.pending
    change ((s.lastID + 1) :: deliveryIDs b.delivered).count id + (ids b.snapshot.pending).count id +
      (ids b.discarded).count id = _
    change (deliveryIDs b.delivered).count id + (ids b.snapshot.pending).count id + (ids b.discarded).count id = _ at h
    rw [List.count_cons]
    simp only [beq_iff_eq]
    split <;> omega

theorem accounted {s : Snapshot S E} {ds : List (Delivery E A)} {xs : List (Command E)}
    (h : Execution p s ds xs) (id : Nat) :
    (deliveryIDs ds).count id + (ids s.pending).count id + (ids xs).count id =
      if 0 < id ∧ id ≤ s.lastID then 1 else 0 := by
  induction h with
  | start => simp [ids, deliveryIDs]; omega
  | rejected _ _ ih => exact ih
  | restarted _ ok ih => rw [restored] at ok; cases ok; exact ih
  | accepted _ ok ih =>
    obtain ⟨next, parts⟩ := admission p ok id
    simp only [deliveryIDs, ids, List.map_append, List.count_append] at ih parts ⊢
    rw [next]
    split at ih <;> split at parts <;> split <;> omega

end ScopedDeferral

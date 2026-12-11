import QueueContract

namespace QueueProofs
open LeanGoFsm.Deferral ScopedDeferral QueueContract

theorem admitted_ids_accounted : partition := fun h => accounted policy h

theorem discarded_never_delivered : neverRedelivered := by
  intro s ds xs h id discarded
  have total := accounted policy h id
  have retired := List.count_pos_iff.mpr discarded
  constructor <;> intro member <;> have positive := List.count_pos_iff.mpr member <;>
    split at total <;> omega

theorem restored_owner : restoreScope :=
  ⟨restored policy, fun saved h => by simp [restore, h]⟩

theorem internal_release_fifo : releasedFIFO := by
  intro workflow generation q last
  let next : Workflow := ⟨workflow, generation, .ReconnectHello⟩
  let owner := some (workflow, generation)
  have batch : release (guarded policy owner) next (configs q) =
      ⟨next, [], applied generation q⟩ := by
    induction q with
    | nil => rfl
    | cons c cs ih =>
      have live : (guarded policy owner).holding next = false := by simp [guarded, policy, owner, next, inChild]
      simp only [configs, List.map_cons, release, live, Bool.false_eq_true, ↓reduceIte]
      change (let rest := release (guarded policy owner) next (configs cs)
              (⟨rest.state, rest.pending, ⟨⟨c.1, .configure c.2⟩, [.child generation c.2]⟩ :: rest.deliveries⟩ :
                Batch Workflow Input Effect)) = _
      rw [ih]
      rfl
  have replay : drain policy owner next (last + 1) (configs q) =
      ⟨⟨next, last + 1, []⟩, applied generation q, []⟩ := by
    unfold drain; rw [batch]; simp [finish, policy, next, owner, inChild]
  let delivery : Delivery Input Effect := ⟨⟨last + 1, .signal .Retry⟩,
    (Device.step .ReconnectProof .Retry).2.map Effect.transport⟩
  change some (let r := drain policy owner next (last + 1) (configs q)
               (⟨r.snapshot, delivery :: r.delivered, r.discarded⟩ : Result Workflow Input Effect)) = _
  rw [replay]

theorem owner_discards_queue : ownerCancellation := by
  intro workflow generation last q
  let caller : Workflow := ⟨workflow, generation, .Offline⟩
  let owner := some (workflow, generation)
  have left : policy.activation caller ≠ owner := by simp [policy, caller, owner, inChild]
  have h := retired policy owner caller (last + 1) q left
  let delivery : Delivery Input Effect := ⟨⟨last + 1, .signal .Cancel⟩,
    (Device.step .ReconnectProof .Cancel).2.map Effect.transport⟩
  change some (let r := drain policy owner caller (last + 1) q
               (⟨r.snapshot, delivery :: r.delivered, r.discarded⟩ : Result Workflow Input Effect)) = _
  rw [h]

theorem other_activation_cannot_replay : differentActivation := fun owner next last q =>
  retired policy owner next last q

end QueueProofs

import DurableAdmission

namespace DurableAdmission.Proofs

private theorem consume_commands (b : Mailbox) (step : Dispatch) (ok : Bool) :
    (consume b step ok).commands = b.commands := by
  cases hs : b.pending <;> cases ok <;> simp [Mailbox.commands, consume, hs, List.append_assoc]

private theorem find_none (b : Mailbox) (id : String) (h : b.find id = none) : id ∉ b.ids := by
  unfold Mailbox.find at h
  split at h
  · contradiction
  · rename_i empty
    have hp : b.pending.find? (fun c => c.id == id) = none := Option.map_eq_none_iff.mp h
    have committed := List.find?_eq_none.mp empty
    have pending := List.find?_eq_none.mp hp
    simp [Mailbox.ids, Mailbox.commands, Function.comp_def]
    exact ⟨fun r hr => by simpa using committed r hr, fun c hc => by simpa using pending c hc⟩

private theorem admit_unique (b : Mailbox) (id input : String) (h : b.ids.Nodup) :
    (admit b id input).1.ids.Nodup := by
  by_cases empty : id = ""
  · simpa [admit, empty] using h
  simp only [admit, empty, ↓reduceIte]
  split
  · exact h
  · rename_i missing
    have fresh := find_none b id missing
    change ((b.committed.map Receipt.command ++ (b.pending ++ [_])).map Command.id).Nodup
    rw [← List.append_assoc, List.map_append]
    apply List.nodup_append.mpr
    refine ⟨h, by simp, ?_⟩
    intro x hx y hy same
    have eq : y = id := by simpa using hy
    exact fresh (same.trans eq ▸ hx)

theorem unique_outcomes : Contract.uniqueOutcomes := by
  intro step b h ops
  induction ops generalizing b with
  | nil =>
    intro id
    dsimp only [run]
    intro mem
    have count := List.nodup_iff_count_of_mem.mp h id mem
    simpa [Mailbox.ids, Mailbox.commands, Function.comp_def, Nat.add_comm] using count
  | cons op rest ih =>
    cases op with
    | admit id input => exact ih _ (admit_unique b id input h)
    | consume ok =>
      apply ih
      simpa [Mailbox.ids, consume_commands] using h

theorem identities_persist : Contract.identitiesPersist := by
  intro step b ops
  induction ops generalizing b with
  | nil => exact ⟨[], by simp [run]⟩
  | cons op rest ih =>
    cases op with
    | consume ok =>
      have later := ih (consume b step ok)
      simpa only [run, consume_commands] using later
    | admit id input =>
      apply List.IsPrefix.trans _ (ih (admit b id input).1)
      by_cases empty : id = ""
      · exact ⟨[], by simp [admit, empty]⟩
      simp only [admit, empty, ↓reduceIte]
      split
      · exact ⟨[], by simp⟩
      · exact ⟨[⟨id, input, b.commands.length + 1⟩], by simp [Mailbox.commands, List.append_assoc]⟩

theorem retry_identity : Contract.retryIdentity := by
  intro b id c status nonempty found
  constructor
  · simp [admit, nonempty, found]
  · intro other diff
    simp [admit, nonempty, found, Ne.symm diff]

theorem first_admission : Contract.firstAdmission := by
  intro b id input nonempty missing
  have fresh := find_none b id missing
  have absentC : b.committed.find? (fun r => r.command.id == id) = none := by
    apply List.find?_eq_none.mpr
    intro r hr eq
    apply fresh
    exact List.mem_map.mpr ⟨r.command, List.mem_append_left _ (List.mem_map.mpr ⟨r, hr, rfl⟩), by simpa using eq⟩
  have absentP : b.pending.find? (fun c => c.id == id) = none := by
    apply List.find?_eq_none.mpr
    intro c hc eq
    apply fresh
    exact List.mem_map.mpr ⟨c, List.mem_append_right _ hc, by simpa using eq⟩
  simp [admit, nonempty, Mailbox.find, absentC, absentP, List.find?_append]

theorem head_commit : Contract.headCommit := by
  intro b step head tail h
  simp [consume, h, Mailbox.commands, List.append_assoc]

theorem failed_restore : Contract.failedRestore := by
  intro store owner step
  funext key
  by_cases same : key = owner
  · subst key
    cases h : (store owner).pending <;> simp [transact, consume, h]
  · simp [transact, same]

theorem instance_isolation : Contract.instanceIsolation := by
  intro store owner f other different
  simp [transact, different]

end DurableAdmission.Proofs

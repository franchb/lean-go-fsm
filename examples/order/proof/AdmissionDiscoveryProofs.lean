import AdmissionDiscovery

namespace AdmissionDiscovery.Proofs
open DurableAdmission

theorem idle : Contract.idle := by
  intro rows
  induction rows with
  | nil => simp [discover]
  | cons r rs ih =>
    by_cases h : r.mailbox.pending = []
    · simp [discover, h, ih]
    · simp [discover, h]

private theorem selection {rows : List Instance} {hit : Selection} (h : discover rows = some hit) :
    rows = hit.skipped ++ hit.selected :: hit.remaining ∧ hit.selected.mailbox.pending ≠ [] ∧
    ∀ row ∈ hit.skipped, row.mailbox.pending = [] := by
  induction rows generalizing hit with
  | nil => simp [discover] at h
  | cons r rs ih =>
    by_cases empty : r.mailbox.pending = []
    · cases sub : discover rs with
      | none => simp [discover, empty, sub] at h
      | some next =>
        obtain ⟨parts, ready, skipped⟩ := ih sub
        simp [discover, empty, sub] at h
        subst hit
        exact ⟨congrArg (List.cons r) parts, ready, by simpa using And.intro empty skipped⟩
    · simp [discover, empty] at h
      subst hit
      exact ⟨rfl, empty, by simp⟩

theorem selected_head : Contract.selectedHead := by
  intro step rows hit h
  obtain ⟨parts, ready, skipped⟩ := selection h
  cases q : hit.selected.mailbox.pending with
  | nil => exact (ready q).elim
  | cons cmd tail =>
    exact ⟨cmd, tail, rfl, parts, skipped, by simp [consume, q], by simp [advance, h]⟩

private theorem backlog_append (a b : List Instance) : backlog (a ++ b) = backlog a + backlog b := by
  induction a with
  | nil => simp [backlog]
  | cons r rs ih => simp [backlog, ih, Nat.add_assoc]

theorem decreases : Contract.decreases := by
  intro step rows hit h
  obtain ⟨cmd, tail, pending, parts, _, consumed, next⟩ := selected_head step rows hit h
  rw [next, parts, backlog_append, backlog_append]
  simp only [backlog, consumed, pending, List.length_cons]
  omega

theorem rollback : Contract.rollback := by
  intro step rows
  cases h : discover rows with
  | none => simp [advance, h]
  | some hit =>
    obtain ⟨parts, _, _⟩ := selection h
    have same : consume hit.selected.mailbox step false = hit.selected.mailbox := by
      cases q : hit.selected.mailbox.pending <;> simp [consume, q]
    simpa [advance, h, same] using parts.symm

private theorem drain (step : Dispatch) (n : Nat) (rows : List Instance) (count : backlog rows = n) :
    discover (runWorker step rows n) = none := by
  induction n generalizing rows with
  | zero =>
    cases h : discover rows with
    | none => simpa [runWorker] using h
    | some hit => have := decreases step rows hit h; omega
  | succ n ih =>
    simp only [runWorker]
    cases h : discover rows with
    | some hit =>
      have := decreases step rows hit h
      apply ih
      omega
    | none =>
      have zero : ∀ (rs : List Instance), (∀ row ∈ rs, row.mailbox.pending = []) → backlog rs = 0 := by
        intro rs
        induction rs with
        | nil => simp [backlog]
        | cons r rs ind =>
          simp only [List.forall_mem_cons]
          rintro ⟨first, rest⟩
          simp [backlog, first, ind rest]
      have := zero rows ((idle rows).mp h)
      omega

theorem finite_drain : Contract.finiteDrain := fun step rows => drain step (backlog rows) rows rfl

end AdmissionDiscovery.Proofs

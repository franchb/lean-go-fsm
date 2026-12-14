import RetryLimit

namespace RetryLimit.Proofs

private theorem count (h : Head) (n : Nat) :
    (poll h n).remaining = h.remaining - n ∧
    (poll h n).remaining + (poll h n).failures = h.remaining + h.failures := by
  induction n with
  | zero => simp [poll]
  | succ n ih =>
    simp only [poll,fail]
    split
    · omega
    · simp only
      omega

theorem bound : Contract.bound := by
  intro row cap n
  have h := (count ⟨row,cap,0⟩ n).2
  simp only [Nat.add_zero] at h
  omega

theorem exhausted : Contract.exhausted := by
  intro row cap n h
  have he := (count ⟨row,cap,0⟩ n).1
  rw [Nat.sub_eq_zero_of_le h] at he
  simp [fail, he]

theorem preserve : Contract.preserve := by
  intro h n
  induction n with
  | zero => rfl
  | succ n ih =>
    simp only [poll, fail]
    split <;> exact ih

end RetryLimit.Proofs

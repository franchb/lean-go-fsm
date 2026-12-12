import Deploy

namespace Eventual

structure Graph (S : Type) where
  pending : S → Prop
  edge : S → S → Prop

variable {S : Type} (g : Graph S)

/-- Stop at the first discharge. No fairness restriction is assumed. -/
def enabled (a b : S) : Prop := g.pending a ∧ g.edge a b

inductive Path : S → S → Prop where
  | one {a b} : enabled g a b → Path a b
  | more {a b c} : enabled g a b → Path b c → Path a c

def reach (s t : S) := s = t ∨ Path g s t

/-- The universal eventuality on maximal paths. A pending node needs a
successor and every possible successor must discharge the obligation. -/
inductive Responds : S → Prop where
  | done {s} : ¬g.pending s → Responds s
  | advance {s} : (∃ t, enabled g s t) →
      (∀ t, enabled g s t → Responds t) → Responds s

def dead (s : S) := g.pending s ∧ ¬∃ t, enabled g s t

def clear (start : S) := ∀ t, reach g start t → ¬dead g t ∧ ¬Path g t t

namespace Contract

def sound : Prop := ∀ (S : Type) (g : Graph S) s, Responds g s → clear g s

def complete : Prop := ∀ (S : Type) (g : Graph S) s (states : List S),
  (∀ t, reach g s t → t ∈ states) → clear g s → Responds g s

end Contract
end Eventual

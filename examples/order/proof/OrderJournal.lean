import Order

namespace OrderJournal
open Order

structure Projection where
  state : State
  version : Nat
  effects : List (Nat × Action)

/-- Step through committed events, including silent refusals. -/
def commit (s : Projection) (e : Event) : Projection :=
  let r := stepResult s.state e
  ⟨r.state, s.version+1, s.effects ++ r.actions.toList.map (s.version+1, ·)⟩

def replay (s : Projection) : List Event → Projection := List.foldl commit s

namespace Contract

def cut : Prop := ∀ s pre post,
  replay (replay s pre) post = replay s (pre ++ post)

def agreement : Prop := ∀ s events,
  let r := replay s events
  r.version = s.version + events.length ∧
  (r.state, r.effects.map Prod.snd) =
    ((machine.runFrom s.state events).1, s.effects.map Prod.snd ++ (machine.runFrom s.state events).2)

end Contract
end OrderJournal

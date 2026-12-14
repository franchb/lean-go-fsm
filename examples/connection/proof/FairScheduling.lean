import Connection

namespace FairScheduling

/-- Candidates are eligible, unlocked runs in durable ticket order.
Each successful dispatch removes one ticket. A still-busy run re-enters
at the tail. New arrivals cannot join ahead of a waiting ticket. -/
structure Turn where
  busy : Bool
  arrivals : List String

def advance (id : String) (waiting : List String) (t : Turn) : List String :=
  waiting ++ (if t.busy then [id] else []) ++ t.arrivals

def serve (turns : Nat → Turn) : Nat → List String → List String
  | 0, _ => []
  | _ + 1, [] => []
  | fuel + 1, id :: waiting =>
    id :: serve (fun n => turns (n + 1)) fuel (advance id waiting (turns 0))

namespace Contract

/-- With two ready runs, a busy first run cannot immediately overtake the second. -/
def rotation : Prop := ∀ turns a b rest,
  serve turns 2 (a :: b :: rest) = [a,b]

/-- A continuously eligible ticket with k eligible tickets ahead is served
within k+1 successful serial selections, even with arbitrary tail arrivals.
The prefix stays available and no older blocked or locked run rejoins it. -/
def boundedService : Prop := ∀ turns (before : List String) id after,
  serve turns (before.length + 1) (before ++ id :: after) = before ++ [id]

end Contract

end FairScheduling

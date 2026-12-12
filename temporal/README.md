# Check every allowed path

Call `temporal.Check(initial, bound, next, safe, goal)` on a finite machine with pure callbacks. Include relevant history in the comparable state. Supply exactly the edges the environment allows. The order example enumerates `EnabledEvents` and calls `Step` for each. Including refused self-loops permits a caller to repeat an unavailable command forever.

Success means every allowed path stays safe until reaching a goal, including that goal, and reaches it within the bound. A witness reports an unsafe state, a non-goal dead end, a cycle or exhaustion of the bound. Replay its events to reproduce the failure. Goal states end the search. To check a longer lifecycle, choose a later goal.

The [Lean contract](../examples/order/proof/OrderTemporal.lean) covers the recursive check and the order model. Every order closes within four enabled commands. Three leave a counterexample in Refunding. The [Go consumer](../tests/consumer/temporal_test.go) checks both bounds against generated code.

The alternate startup fixture enables a silent Ship self-loop in Created. The proof checks both variants by characterizing exactly when the four-step bound holds. [The stock check](../tests/OrderProgress.lean) requires the bound unconditionally on the shipped machine.

## Check eventual response without a step bound

Call `temporal.Eventually(start, next, pending, maxStates)` for a finite obligation. Include outstanding work, receiver state and any scheduling constraints in the comparable configuration. A false pending flag ends the path. Enumerate every allowed step in next. Count a refusal only when it is a real environmental step. There is no fairness assumption.

A nil result means every maximal path responds. DeadEnd gives a pending path with no possible step. Cycle gives a prefix and repeatable loop. CanReachGoal distinguishes a loop with an optional escape to completion from one with no path to completion. A resource limit returns Incomplete, never success. Zero removes the state limit. The iterative search uses space linear in the explored graph.

[Lean](../examples/deploy/proof/Eventual.lean) characterizes universal response by absence of a reachable pending dead end or cycle for finite reachable configurations. [Go tests](eventual_test.go) compare the search with backward elimination on all three-vertex directed graphs. The [consumer](../tests/consumer/eventual_test.go) replays counterexamples and checks a 50,000-step chain.

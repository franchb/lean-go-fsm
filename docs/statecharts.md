# Hierarchical transition semantics

A `LeanGoFsm.Statechart` has one active leaf. The `path` of a leaf lists its ancestors and the leaf itself in outermost-first order. `initialLeaf` gives the leaf reached by following the initial child of each composite. Prove `chart.WellFormed` to check that paths agree on ancestry, default descent is consistent, and remembered composites have independent slots. The [executable cases](../tests/Statechart.lean) include a three-level tree.

- **Start.** Enter the declared initial leaf's path from the outside in, emitting each entry action in order. An application restoring a configuration resumes with its saved leaf and history. Calling `start` would produce fresh entry actions.
- **Resolution.** Offer one event to the leaf, then each ancestor. The first handler wins. With no handler, keep the entire configuration and emit nothing. A `stay` handler may emit actions and consumes the event.
- **External transitions.** Retain the common strict ancestors of the declaring source and target node. Exit the old suffix from leaf to parent, emit the transition's actions, then enter the new suffix from parent to leaf. Siblings retain their common parent. An external self-transition exits and re-enters the declaring node.
- **Internal transitions.** Use `.internal target actions` on a composite to enter a proper descendant while retaining the composite and its ancestors. The current descendants exit from the inside out, the transition actions run, and the target's path enters from the outside in, including its default children. Exited composites record history. The retained source keeps its own history slot. A self-target or a target outside the declaring source follows the external transition rules. Internal transitions take a direct node target. [Interpreter and retention theorem](../Lean/LeanGoFsm/Statechart.lean)
- **Shallow history.** When a composite exits, save its active direct child. A history target enters that child and follows its ordinary initial descent. The first visit uses the composite's declared initial descent. History is recorded before resolving a history target on the same transition.
- **Flattening.** `chart.flatten` builds a finite table indexed by the active leaf, all history slots, and the event. `flatten_step`, `flatten_runFrom`, and `flatten_trace` prove agreement with the interpreter, including ordered entry and exit actions. Table size grows with the number of independently remembered composites.

The supported subset shares innermost-first dispatch, internal descendant transitions, and direct-child history with [SCXML](https://www.w3.org/TR/scxml/). Every event takes one step. There are no parallel regions, completion events, eventless microsteps, deferred events, or UML transition conflicts. The first history target always uses the composite's default descent. Timer delivery, storage, and execution of emitted actions belong to the Go application.

The connection model declares `RestartHandshake` once on `Connected`. From `Open`, the generated Go step emits `ResetHandshake, ArmHandshakeTimer`. From `Handshaking`, it first emits `CancelHandshakeTimer`. Both paths end in `Handshaking` with the same socket. The Go test restores a JSON control snapshot while the application still owns its transport. [Connection chart](../examples/connection/source/ConnectionChart.lean) · [Go consumer](../tests/consumer/handshake_test.go)

## Generate a Go package

Define a named table with `def table := chart.table wellFormed stateName eventName actionName`. Give each reachable configuration a unique, stable identifier that includes its history. Declare `specialize_fsm Workflow from table` in the extraction module. It emits the ordinary flat DSL definitions for reachable configurations, and a `Workflow.startResult` root. Include that root in the proof contract to expose `Start() (State, []Action)` in Go. Use `Start` once when creating a workflow. Resume from the saved state with `Step`.

Specialization runs while elaborating the machine. The extracted transition contains a flat case table. Bind the particular specialized table back to the statechart in the model's proof contract, so changing the generated table also requires passing its correspondence proof.

The upload model supplies node names alongside its flat table to expose membership queries in Go.

```lean
def nodes := chart.nodePaths stateName shortName
-- In the extraction module:
specialize_fsm Upload from UploadChart.table with_nodes UploadChart.nodes
```

Select the `Upload.inState` root in the proof contract. The resulting `InState(state, node)` tests the root-to-leaf path for the active configuration. Shallow history only determines which leaf to restore on a later transition. The upload contract proves membership for every configuration and node using the original chart's path.

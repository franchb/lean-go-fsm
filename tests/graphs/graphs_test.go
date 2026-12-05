//go:build graphcheck

package graphs_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	conn "github.com/franchb/lean-go-fsm/examples/connection/machine"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	upload "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

type row struct {
	Source, Event, Target string
	Actions               []string
}
type table struct {
	Schema, Machine, Initial string
	States, Events, Actions  []string
	Transitions              []row
}
type edge struct{ from, to, label string }

func command(t *testing.T, dir, program string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if e, ok := err.(*exec.ExitError); ok {
		t.Fatalf("%s %v: %v\n%s", program, args, err, e.Stderr)
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func exported(t *testing.T, root, cli, model string) (table, []byte) {
	t.Helper()
	dir := filepath.Join(root, "examples", strings.ToLower(model))
	source := filepath.Join(dir, "source", model+".lean")
	data := command(t, root, cli, "export", source)
	var tab table
	if err := json.Unmarshal(data, &tab); err != nil {
		t.Fatal(err)
	}
	if tab.Schema != "lean-go-fsm/table/v1" || tab.Machine != model {
		t.Fatalf("unexpected export %q %q", tab.Schema, tab.Machine)
	}
	saved := filepath.Join(t.TempDir(), "table.json")
	if err := os.WriteFile(saved, data, 0600); err != nil {
		t.Fatal(err)
	}
	fromTable := command(t, root, cli, "graph", saved)
	fromLean := command(t, root, cli, "graph", source)
	if !bytes.Equal(fromLean, fromTable) {
		t.Fatal("independent Lean evaluations produced different DOT")
	}
	path := filepath.Join(dir, "model.dot")
	golden, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(golden, fromLean) {
		t.Fatalf("stale %s: regenerate with lean-go-fsm graph %s", path, source)
	}
	return tab, command(t, root, "dot", "-Tdot_json", path)
}

func ids[V fmt.Stringer](values []V) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = v.String()
	}
	return out
}

func sameInventory(t *testing.T, got, want []string) {
	t.Helper()
	a, b := slices.Clone(got), slices.Clone(want)
	slices.Sort(a)
	slices.Sort(b)
	if !slices.Equal(a, b) {
		t.Fatalf("inventory = %v, want %v", a, b)
	}
}

// Read Graphviz's parsed nodes and multiedges independently of the renderer.
func parsedEdges(t *testing.T, data []byte, tab table) map[edge]int {
	t.Helper()
	var graph struct {
		Objects []struct {
			ID          int `json:"_gvid"`
			Name, Label string
		}
		Edges []struct {
			Tail, Head int
			Label      string
		}
	}
	if err := json.Unmarshal(data, &graph); err != nil {
		t.Fatal(err)
	}
	names := map[int]string{}
	var states []string
	for _, n := range graph.Objects {
		names[n.ID] = n.Name
		if n.Name != "__initial" {
			states = append(states, n.Name)
			if n.Label != strings.TrimPrefix(n.Name, tab.Machine+".State.") {
				t.Errorf("incorrect label %q for %s", n.Label, n.Name)
			}
		}
	}
	sameInventory(t, states, tab.States)
	edges := map[edge]int{}
	for _, e := range graph.Edges {
		edges[edge{names[e.Tail], names[e.Head], e.Label}]++
	}
	return edges
}

func check[S, E, A fmt.Stringer](t *testing.T, root, cli, model string, initial S, states []S, events []E, actions []A, enabled func(S, E) bool, step func(S, E) (S, []A)) {
	t.Helper()
	tab, graph := exported(t, root, cli, model)
	sameInventory(t, tab.States, ids(states))
	sameInventory(t, tab.Events, ids(events))
	sameInventory(t, tab.Actions, ids(actions))
	if tab.Initial != initial.String() {
		t.Fatalf("initial = %s, want %s", tab.Initial, initial)
	}
	edges := parsedEdges(t, graph, tab)
	start := edge{"__initial", initial.String(), ""}
	if edges[start] != 1 {
		t.Fatalf("expected one initial edge to %s", initial)
	}
	delete(edges, start)
	rows := map[[2]string]row{}
	for _, r := range tab.Transitions {
		k := [2]string{r.Source, r.Event}
		if _, exists := rows[k]; exists {
			t.Fatalf("duplicate table row %v", k)
		}
		rows[k] = r
	}
	for _, s := range states {
		for _, e := range events {
			key := [2]string{s.String(), e.String()}
			r, listed := rows[key]
			if want := enabled(s, e); listed != want {
				t.Fatalf("handler presence for %v = %v, want %v", key, listed, want)
			}
			next, as := step(s, e)
			if !listed {
				if next.String() != s.String() || len(as) != 0 {
					t.Fatalf("implicit default changed %v", key)
				}
				continue
			}
			if r.Target != next.String() || !slices.Equal(r.Actions, ids(as)) {
				t.Fatalf("row for %v = %+v; Step gives %s %v", key, r, next, as)
			}
			delete(rows, key)
			label := strings.TrimPrefix(e.String(), model+".Event.")
			var outputs []string
			for _, a := range as {
				outputs = append(outputs, strings.TrimPrefix(a.String(), model+".Action."))
			}
			if len(outputs) > 0 {
				label += " / " + strings.Join(outputs, ", ")
			}
			want := edge{s.String(), next.String(), label}
			if edges[want] != 1 {
				t.Fatalf("expected one parsed DOT edge %+v; found %d", want, edges[want])
			}
			delete(edges, want)
		}
	}
	if len(rows) != 0 || len(edges) != 0 {
		t.Fatalf("unexpected rows %v or graph edges %v", rows, edges)
	}
}

func TestExampleGraphs(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(t.TempDir(), "lean-go-fsm")
	command(t, root, "go", "build", "-o", cli, "./cmd/lean-go-fsm")
	t.Run("Order", func(t *testing.T) {
		check(t, root, cli, "Order", order.Initial(),
			[]order.State{
				order.StateCreated(),
				order.StatePaid(),
				order.StateShipped(),
				order.StateDelivered(),
				order.StateRefunding(),
				order.StateCancelled(),
			},
			[]order.Event{
				order.EventPay(),
				order.EventShip(),
				order.EventDeliver(),
				order.EventCancel(),
				order.EventRefund(),
			},
			[]order.Action{
				order.ActionCharge(),
				order.ActionDispatch(),
				order.ActionConfirm(),
				order.ActionRefund(),
				order.ActionCloseOrder(),
			},
			order.Enabled, order.Step)
	})
	t.Run("Connection", func(t *testing.T) {
		check(t, root, cli, "Connection", conn.Initial(),
			[]conn.State{
				conn.StateIdle(),
				conn.StateConnecting(),
				conn.StateOpen(),
				conn.StateClosing(),
				conn.StateClosed(),
				conn.StateHandshaking(),
			},
			[]conn.Event{
				conn.EventConnect(),
				conn.EventReady(),
				conn.EventClose(),
				conn.EventAck(),
				conn.EventRestartHandshake(),
			},
			[]conn.Action{
				conn.ActionDial(),
				conn.ActionOpen(),
				conn.ActionBeginClose(),
				conn.ActionRelease(),
				conn.ActionCancelHandshakeTimer(),
				conn.ActionResetHandshake(),
				conn.ActionArmHandshakeTimer(),
			},
			conn.Enabled, conn.Step)
	})
	t.Run("Upload", func(t *testing.T) {
		check(t, root, cli, "Upload", upload.Initial(),
			[]upload.State{
				upload.StateCancelledFresh(),
				upload.StateIdleFresh(),
				upload.StateCancelledAfterSending(),
				upload.StateCancelledAfterAwaitingAck(),
				upload.StateAwaitingAckAfterSending(),
				upload.StateSendingAfterSending(),
				upload.StatePausedAfterSending(),
				upload.StateSendingAfterAwaitingAck(),
				upload.StateAwaitingAckAfterAwaitingAck(),
				upload.StatePausedAfterAwaitingAck(),
				upload.StateDoneAfterAwaitingAck(),
				upload.StateAwaitingAckFresh(),
				upload.StateSendingFresh(),
			},
			[]upload.Event{
				upload.EventBegin(),
				upload.EventSent(),
				upload.EventAck(),
				upload.EventTimeout(),
				upload.EventPause(),
				upload.EventResume(),
				upload.EventCancel(),
				upload.EventIgnore(),
			},
			[]upload.Action{
				upload.ActionSendPart(),
				upload.ActionArmTimer(),
				upload.ActionCancelTimer(),
				upload.ActionCommit(),
				upload.ActionAbandon(),
			},
			upload.Enabled, upload.Step)
	})
}

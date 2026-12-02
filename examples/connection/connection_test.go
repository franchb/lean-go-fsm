package connection_test

import (
	"testing"

	conn "github.com/franchb/lean-go-fsm/examples/connection/machine"
	"github.com/franchb/lean-go-fsm/internal/oracletest"
)

var model = oracletest.Model[conn.State, conn.Event, conn.Action]{
	States: []conn.State{conn.StateIdle(), conn.StateConnecting(), conn.StateOpen(), conn.StateClosing(), conn.StateClosed()},
	Events: []conn.Event{conn.EventConnect(), conn.EventReady(), conn.EventClose(), conn.EventAck()},
	Step:   conn.Step,
}

func TestTransitions(t *testing.T) { model.CheckTable(t) }
func FuzzStep(f *testing.F)        { model.Fuzz(f) }

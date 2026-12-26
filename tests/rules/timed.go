package policy

import (
	"slices"

	"github.com/franchb/lean-go-fsm/gotable"
)

// Each attempt can be cancelled, timed out or retried at either call site.
func TimedHandshake() (gotable.Table[string, string, string], error) {
	c := Shared
	c.Name = "TimedHandshake"
	c.Child.Events = append(slices.Clone(c.Child.Events), "expired", "again", "restart")
	c.Child.Actions = append(slices.Clone(c.Child.Actions), "arm", "disarm")
	c.Child.Timers = []gotable.Timer[State, Event, Action]{{Owner: "active", Target: "fail", Arm: "arm", Cancel: "disarm", Timeout: "expired", Delay: 5}}
	c.Child.Handlers = append(slices.Clone(c.Child.Handlers), gotable.Handler[State, Event, Action]{Source: "active", Event: "restart", Target: "active"})
	c.Rows = []Row{{Source: "denied", Event: "again", Target: "ready"}, {Source: "offline", Event: "again", Target: "ready"}, {Source: "online", Event: "again", Target: "ready"}}
	return c.Flatten()
}

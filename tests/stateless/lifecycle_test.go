package link_test

import (
	"slices"
	"strings"
	"testing"

	"example.org/link"
	m "example.org/link/session"
)

func TestLifecycle(t *testing.T) {
	triggers := map[string]m.Event{"probe": m.EventProbe(), "login": m.EventLogin(), "recover": m.EventRecover(), "logout": m.EventLogout(), "ping": m.EventPing(),
		"ready": m.EventReady(), "reconnect": m.EventReconnect(), "reset": m.EventReset(), "retry": m.EventRetry()}
	leaves := map[string]m.State{"offline": m.StateOffline(), "hello": m.StateHello(), "open": m.StateOpen()}
	for name, prefix := range map[string][]string{"offline": nil, "hello": {"login"}, "open": {"login", "ready"}} {
		for trigger := range triggers {
			t.Run(name+"/"+trigger, func(t *testing.T) {
				var actual []string
				sm := link.Session(func(s string) { actual = append(actual, s) })
				state := m.Initial()
				if len(actual) > 0 {
					t.Fatal("construction ran entry hooks")
				}
				for _, command := range append(slices.Clone(prefix), trigger) {
					actual = nil
					e := triggers[command]
					allowed, err := sm.CanFire(command)
					if err != nil || allowed != m.Enabled(state, e) {
						t.Fatal(command, allowed, err)
					}
					err = sm.Fire(command)
					next, actions := m.Step(state, e)
					leaf := sm.MustState().(string)
					if want, ok := leaves[leaf]; !ok || next != want || allowed != (err == nil) {
						t.Fatal(command, leaf, next, err)
					}
					var got []string
					for _, action := range actions {
						label := strings.TrimPrefix(action.String(), "StatelessSession.Action.")
						got = append(got, strings.ToLower(label[:1])+label[1:])
					}
					if !slices.Equal(got, actual) {
						t.Fatalf("%s: generated %v, upstream %v", command, got, actual)
					}
					state = next
				}
			})
		}
	}
}

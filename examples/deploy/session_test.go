package deploy_test

import (
	"encoding/json"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/deploy"
	model "github.com/franchb/lean-go-fsm/examples/deploy/machine"
)

func TestSessionCodecRejectsInconsistentHolds(t *testing.T) {
	held, _ := deploy.Step(deploy.New(), model.InputPromote())
	b, err := json.Marshal(held)
	if err != nil {
		t.Fatal(err)
	}
	var restored deploy.Session
	if err := json.Unmarshal(b, &restored); err != nil || restored != held {
		t.Fatalf("round trip = %+v, %v; want %+v", restored, err, held)
	}
	live, _ := json.Marshal(model.StateLive())
	staged, _ := json.Marshal(model.StateStaged())
	for name, raw := range map[string]string{
		"missing pending": `{"state":` + string(staged) + `,"attempt":1}`,
		"pending live":    `{"state":` + string(live) + `,"attempt":1,"pending":true}`,
		"pending token 0": `{"state":` + string(staged) + `,"attempt":0,"pending":true}`,
	} {
		if err := json.Unmarshal([]byte(raw), &restored); err == nil {
			t.Errorf("%s: accepted %s", name, raw)
		}
	}
}

package policy

import "github.com/franchb/lean-go-fsm/gotable"

type Level uint8

type Reading = gotable.Value[State, Level]
type Signal = gotable.Value[Event, Level]
type SensorRule = gotable.Guarded[State, Event, Action, Level]

var Sensor = gotable.DataChart[State, Event, Action, Level]{
	Name: "Sensor", Initial: Reading{Kind: "peak", N: 0},
	Configs: []Reading{{Kind: "peak", N: 0}, {Kind: "peak", N: 1}, {Kind: "peak", N: 2}},
	Inputs:  []Signal{{Kind: "sample", N: 0}, {Kind: "sample", N: 1}, {Kind: "sample", N: 2}, {Kind: "clear", N: 0}},
	Actions: []Action{"record"},
	Rows: []SensorRule{
		{Source: "peak", Event: "sample", When: gotable.Greater, Target: "peak", Update: gotable.StorePayload, Actions: []Action{"record"}},
		{Source: "peak", Event: "sample", When: gotable.LessEqual, Refuse: true},
		{Source: "peak", Event: "clear", When: gotable.Any, Target: "peak", Update: gotable.SetValue, Constant: 0},
	},
}

package fsmtest

import (
	"math"
	"strings"
	"testing"
)

const edge = `{"schema":"lean-go-fsm/typed-fixtures/v2","machine":"counter",
"initial":{"state":"ready","data":0},
"classes":[{"name":"edge","enabled":true},{"name":"late","enabled":false}],"reasons":["closed"],
"cases":[[{"source":"ready","target":"done","input":18446744073709551615,"enabled":true,"class":"edge","reason":"none","data":18446744073709551615,"effects":[2,1]},
{"source":"done","target":"done","input":0,"enabled":false,"class":"late","reason":"closed","data":18446744073709551615,"effects":[]}]]}`

func TestTypedSpecValidation(t *testing.T) {
	for _, tc := range [][2]string{
		{"typed-fixtures/v2", "typed-fixtures/v9"},
		{`"source":"done"`, `"source":"ready"`},
		{`"enabled":false,"class"`, `"enabled":true,"class"`},
		{`"class":"late"`, `"class":"other"`},
		{`"reason":"closed"`, `"reason":"none"`},
		{`"reasons":["closed"]`, `"reasons":["closed","other"]`},
		{`"effects":[]`, `"effects":null`},
		{`"classes":[`, `"classes":[{"name":"unused","enabled":true},`},
	} {
		if _, err := ParseTyped([]byte(strings.Replace(edge, tc[0], tc[1], 1))); err == nil {
			t.Fatal("accepted invalid suite", tc)
		}
	}
	if _, err := ParseTyped([]byte(edge), "other"); err == nil {
		t.Fatal("accepted another machine")
	}
}

func TestTypedDataAndOrder(t *testing.T) {
	spec, err := ParseTyped([]byte(edge), "counter")
	if err != nil {
		t.Fatal(err)
	}
	type obs = TypedObservation[uint64, int]
	type adapter = TypedAdapter[uint64, uint64, int]
	newHandler := func() adapter {
		state := obs{State: "ready"}
		return adapter{
			Send: func(id string, n uint64) (bool, string, error) {
				if id == "1" {
					if n != math.MaxUint64 {
						t.Fatal("rounded input", n)
					}
					state = obs{State: "done", Data: n, Effects: []int{2, 1}}
					return true, "none", nil
				}
				return false, "closed", nil
			},
			Observe: func() (obs, error) { return state, nil },
		}
	}
	if err := ReplayTyped(spec, newHandler, CheckEffects(), CheckReasons()); err != nil {
		t.Fatal(err)
	}
	if err := ReplayTyped(spec, func() adapter {
		a := newHandler()
		read := a.Observe
		a.Observe = func() (obs, error) {
			v, e := read()
			if len(v.Effects) != 0 {
				v.Effects = []int{1, 2}
			}
			return v, e
		}
		return a
	}); err == nil {
		t.Fatal("missed reordered effects")
	}
}

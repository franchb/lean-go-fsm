package migration_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/migration"
)

const oldExport = `{"schema":"lean-go-fsm/table/v1","machine":"Job","initial":"Job.State.A","states":["Job.State.A","Job.State.B"],"events":[],"actions":[],"transitions":[]}`
const renameJSON = `[["Job.State.A","Job.State.C"]]`

func plan(t *testing.T) *migration.Plan {
	t.Helper()
	next := strings.ReplaceAll(oldExport, "Job.State.A", "Job.State.C")
	p, err := migration.New([]byte(oldExport), []byte(next), []byte(renameJSON))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMigratePreservesWireAndIsIdempotent(t *testing.T) {
	p := plan(t)
	const old = " \n" + `{ "extension":{"state":"Job.State.A","n":12345678901234567890}, "state" : "Job.State.\u0041", "machine":"Job", "version":1 }` + "\n"
	want := strings.Replace(old, `"Job.State.\u0041"`, `"Job.State.C"`, 1)
	raw := []byte(old)
	got, err := p.Migrate(raw)
	if err != nil || string(got) != want || string(raw) != old {
		t.Fatalf("migrate = %s, %v", got, err)
	}
	for _, current := range []string{want, strings.Replace(want, "Job.State.C", "Job.State.B", 1)} {
		in := []byte(current)
		got, err := p.Migrate(in)
		if err != nil || !bytes.Equal(got, in) {
			t.Fatalf("current state changed: %s, %v", got, err)
		}
		got[0] = 'X'
		if string(in) != current {
			t.Fatal("result aliases input")
		}
	}
}

func TestMigrateRejectsInvalidSnapshots(t *testing.T) {
	p := plan(t)
	const wire = `{"version":1,"machine":"Job","state":"Job.State.A"}`
	for _, bad := range []string{
		"", "null", "[]", "{}", wire + " true", wire[:len(wire)-1],
		strings.Replace(wire, "Job.State.A", "Job.State.Unknown", 1),
		strings.Replace(wire, "1", "2", 1), strings.Replace(wire, `"Job"`, `"Other"`, 1),
		strings.Replace(wire, `"state"`, `"state":"Job.State.B","state"`, 1),
		strings.Replace(wire, `"state"`, `"State":"Job.State.B","state"`, 1),
		strings.Replace(wire, `"state"`, `"st\u0061te":"Job.State.B","state"`, 1),
		strings.Replace(wire, `"Job.State.A"`, "null", 1),
	} {
		in := []byte(bad)
		got, err := p.Migrate(in)
		if err == nil || got != nil || string(in) != bad {
			t.Errorf("accepted or changed %q: %s, %v", bad, got, err)
		}
	}
}

func TestNewValidatesBothExportsAndMap(t *testing.T) {
	next := strings.ReplaceAll(oldExport, "Job.State.A", "Job.State.C")
	for _, inputs := range [][3]string{{"{}", next, renameJSON}, {oldExport, "{}", renameJSON}, {oldExport, next, "[]"}} {
		if p, err := migration.New([]byte(inputs[0]), []byte(inputs[1]), []byte(inputs[2])); p != nil || err == nil {
			t.Fatal("accepted invalid migration inputs")
		}
	}
}

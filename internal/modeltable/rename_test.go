package modeltable

import "testing"

func TestRenames(t *testing.T) {
	old := Table{Machine: "M", States: []string{"M.State.A", "M.State.B", "M.State.K"}}
	next := Table{Machine: "M", States: []string{"M.State.X", "M.State.Y", "M.State.K"}}
	good := `[["M.State.A","M.State.X"],["M.State.B","M.State.Y"]]`
	renames, err := Renames(old, next, []byte(good))
	if err != nil || len(renames) != 2 || renames["M.State.B"] != "M.State.Y" {
		t.Fatalf("renames = %v, %v", renames, err)
	}
	for _, invalid := range []string{
		"null", "[]", `[["M.State.A"]]`, `[["M.State.K","M.State.X"]]`,
		`[["M.State.A","M.State.K"]]`, `[["M.State.Missing","M.State.X"]]`,
		`[["M.State.A","M.State.Missing"]]`, `[["M.State.A","M.State.X"]]`,
		`[["M.State.A","M.State.X"],["M.State.B","M.State.X"]]`,
		`[["M.State.A","M.State.X"],["M.State.A","M.State.Y"]]`,
	} {
		if got, err := Renames(old, next, []byte(invalid)); err == nil || got != nil {
			t.Errorf("accepted %s", invalid)
		}
	}
	next.Machine = "Other"
	if _, err := Renames(old, next, []byte(good)); err == nil {
		t.Fatal("accepted machine change")
	}
}

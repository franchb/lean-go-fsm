package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImportLooplabPublishesOneCompleteProject(t *testing.T) {
	source := filepath.Join("..", "..", "tests", "looplab", "door.go")
	dest := filepath.Join(t.TempDir(), "model")
	for range 2 {
		if err := importLooplab(source, "NewDoor", dest); err != nil {
			t.Fatal(err)
		}
	}
	model := filepath.Join(dest, "proof", "LooplabNewDoorContract.lean")
	content, err := os.ReadFile(model)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{`(("closed", "open"), "open")`, `(("ajar", "open"), "open")`} {
		if !strings.Contains(string(content), row) {
			t.Errorf("missing normalized row %s", row)
		}
	}
	if err := os.WriteFile(model, []byte("-- user edit"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := importLooplab(source, "NewDoor", dest); err == nil {
		t.Fatal("overwrote an edited model")
	}
	content, err = os.ReadFile(model)
	if err != nil || string(content) != "-- user edit" {
		t.Fatalf("existing model = %q, %v", content, err)
	}
}

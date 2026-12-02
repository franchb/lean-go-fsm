package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyExistingPreservesExtraAndEditedFiles(t *testing.T) {
	stage, dest := t.TempDir(), t.TempDir()
	write := func(dir, name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(stage, "step.go", "generated")
	write(dest, "step.go", "generated")
	if err := verifyExisting(stage, dest); err != nil {
		t.Fatal(err)
	}
	write(dest, "user.go", "extra")
	if err := verifyExisting(stage, dest); err == nil {
		t.Fatal("accepted extra file")
	}
	if err := os.Remove(filepath.Join(dest, "user.go")); err != nil {
		t.Fatal(err)
	}
	write(dest, "step.go", "modified")
	if err := verifyExisting(stage, dest); err == nil {
		t.Fatal("accepted modified file")
	}
	b, err := os.ReadFile(filepath.Join(dest, "step.go"))
	if err != nil || string(b) != "modified" {
		t.Fatalf("changed existing output: %q, %v", b, err)
	}
}

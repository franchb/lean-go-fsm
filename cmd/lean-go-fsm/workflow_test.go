package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkflowGenerator(t *testing.T) {
	target := filepath.Join(t.TempDir(), "adapter")
	generate := func(model string) error {
		return generateWorkflow(filepath.Join("..", "..", "examples", model, "machine"), target)
	}
	if err := generate("order"); err == nil {
		t.Fatal("accepted missing typed roots")
	}
	if err := generate("upload"); err != nil {
		t.Fatal(err)
	}
	if err := generate("upload"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "user.txt"), []byte("keep"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := generate("upload"); err == nil {
		t.Fatal("ignored extra files")
	}
}

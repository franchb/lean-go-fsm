package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflowRequiresSnapshots(t *testing.T) {
	upload := filepath.Join("..", "..", "examples", "upload")
	c, err := stageProject(filepath.Join(upload, "source", "Upload.lean"), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(filepath.Join(dir, "internal"), os.DirFS(filepath.Join(upload, "machine", "internal"))); err != nil {
		t.Fatal(err)
	}
	if err := writeAPI(dir, dir, c, false); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "adapter")
	if err := generateWorkflow(dir, target); err == nil || !strings.Contains(err.Error(), "--snapshot=none") {
		t.Fatalf("expected a snapshot diagnostic, got %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("expected no adapter, got %v", err)
	}
}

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

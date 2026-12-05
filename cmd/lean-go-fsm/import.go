package main

import (
	"bytes"
	"embed"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/franchb/lean-go-fsm/internal/looplab"
)

//go:embed looplab/*.tmpl
var looplabFiles embed.FS

var looplabTemplates = template.Must(template.New("looplab").Funcs(template.FuncMap{
	"ctor": looplabConstructor,
}).ParseFS(looplabFiles, "looplab/*.tmpl"))

// Escape already-capitalized labels, reserved Lean tokens, and the escape prefix
// so distinct upstream labels always have distinct Lean constructors.
func looplabConstructor(name string) string {
	id := strings.ToUpper(name[:1]) + name[1:]
	if name == id || id == "Prop" || id == "Sort" || id == "Type" || strings.HasPrefix(id, "Raw_") {
		return "Raw_" + name
	}
	return id
}

func importLooplab(filename, factory, dest string) error {
	table, err := looplab.Parse(filename, factory)
	if err != nil {
		return err
	}
	dest = filepath.Clean(dest)
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".looplab-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, file := range []struct{ template, path string }{
		{"source.lean.tmpl", filepath.Join("source", table.Module+".lean")},
		{"contract.lean.tmpl", filepath.Join("proof", table.Module+"Contract.lean")},
		{"proof.lean.tmpl", filepath.Join("proof", table.Module+"Proofs.lean")},
		{"contract.json.tmpl", "proof-contract.json"},
	} {
		var out bytes.Buffer
		if err := looplabTemplates.ExecuteTemplate(&out, file.template, table); err != nil {
			return err
		}
		path := filepath.Join(stage, file.path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(path, out.Bytes(), 0644); err != nil {
			return err
		}
	}
	return publishGenerated(stage, dest)
}

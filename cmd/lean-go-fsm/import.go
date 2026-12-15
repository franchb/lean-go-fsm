package main

import (
	"bytes"
	"embed"
	"encoding/hex"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"text/template"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
	"github.com/franchb/lean-go-fsm/internal/looplab"
	"github.com/franchb/lean-go-fsm/internal/stateless"
)

//go:embed looplab/*.tmpl stateless/*.tmpl gotable/*.tmpl
var importFiles embed.FS

var looplabTemplates = template.Must(template.New("looplab").Funcs(template.FuncMap{
	"ctor": looplabConstructor,
}).ParseFS(importFiles, "looplab/*.tmpl"))

// Escape already-capitalized labels, reserved Lean tokens, and the escape prefix
// so distinct upstream labels always have distinct Lean constructors.
func looplabConstructor(name string) string {
	id := strings.ToUpper(name[:1]) + name[1:]
	if name == id || id == "Prop" || id == "Sort" || id == "Type" || strings.HasPrefix(id, "Raw_") {
		return "Raw_" + name
	}
	return id
}

// Keep readable constructor names where possible and reserve one prefix for UTF-8 bytes.
func statelessConstructor(label string) string {
	if gofactory.PlainIdentifier.MatchString(label) {
		if name := looplabConstructor(label); !strings.HasPrefix(name, "GoLabel_") {
			return name
		}
	}
	return "GoLabel_" + hex.EncodeToString([]byte(label))
}

func leanString(label string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range label {
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteRune(c)
		case c < 32 || c == 127:
			fmt.Fprintf(&b, "\\x%02x", c)
		default:
			b.WriteRune(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Monomorphic byte lists carry the original UTF-8 labels across extraction.
func leanLabelBytes(label string) string {
	var b strings.Builder
	for _, value := range []byte(label) {
		fmt.Fprintf(&b, "(.cons %d ", value)
	}
	b.WriteString(".nil")
	b.WriteString(strings.Repeat(")", len(label)))
	return b.String()
}

func leanGuard(g stateless.Guard) string {
	if len(g) == 0 {
		return "true"
	}
	ops := map[token.Token]string{token.EQL: "==", token.NEQ: "!=", token.GTR: ">", token.GEQ: "≥", token.LSS: "<", token.LEQ: "≤"}
	parts := make([]string, len(g))
	for i, c := range g {
		parts[i] = fmt.Sprintf("(x %s %d)", ops[c.Op], c.Value)
	}
	return strings.Join(parts, " && ")
}

var statelessTemplates = template.Must(template.New("stateless").Funcs(template.FuncMap{
	"ctor": statelessConstructor, "quote": leanString, "guard": leanGuard, "labelBytes": leanLabelBytes,
}).ParseFS(importFiles, "stateless/*.tmpl"))

func importStateless(filename, factory, dest string) error {
	model, err := stateless.Parse(filename, factory)
	if err != nil {
		return err
	}
	return writeImport(dest, model.Module, statelessTemplates, model)
}

func importLooplab(filename, factory, dest string) error {
	table, err := looplab.Parse(filename, factory)
	if err != nil {
		return err
	}
	return writeImport(dest, table.Module, looplabTemplates, table)
}

func writeImport(dest, module string, templates *template.Template, model any) error {
	dest = filepath.Clean(dest)
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".fsm-import-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, file := range []struct{ template, path string }{
		{"source.lean.tmpl", filepath.Join("source", module+".lean")},
		{"contract.lean.tmpl", filepath.Join("proof", module+"Contract.lean")},
		{"proof.lean.tmpl", filepath.Join("proof", module+"Proofs.lean")},
		{"contract.json.tmpl", "proof-contract.json"},
	} {
		var out bytes.Buffer
		if err := templates.ExecuteTemplate(&out, file.template, model); err != nil {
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

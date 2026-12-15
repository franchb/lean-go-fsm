package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"text/template"

	"github.com/franchb/lean-go-fsm/gotable"
)

var goTableTemplates = template.Must(template.New("gotable").Funcs(template.FuncMap{
	"ctor": statelessConstructor, "quote": leanString,
}).ParseFS(importFiles, "gotable/*.tmpl"))

type checkedTable struct {
	gotable.Table[string, string, string]
	Safety  []gotable.Certificate
	Failure *gotable.Violation
}

func importGo(path, dest string) error       { return writeGoModel(path, dest, nil) }
func counterexample(path, dest string) error { return writeGoModel(path, dest, os.Stdout) }

func writeGoModel(path, dest string, witness io.Writer) error {
	var src io.Reader = os.Stdin
	if path != "-" {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		src = f
	}
	t, err := gotable.Read(src)
	if err != nil {
		return err
	}
	certs, err := t.Check()
	if witness != nil {
		var v *gotable.Violation
		if err == nil {
			return fmt.Errorf("no failing safety property")
		}
		if !errors.As(err, &v) {
			return err
		}
		if err := writeImport(dest, t.Module(), goTableTemplates, checkedTable{Table: t, Failure: v}); err != nil {
			return err
		}
		return json.NewEncoder(witness).Encode(v)
	}
	if err != nil {
		return err
	}
	return writeImport(dest, t.Module(), goTableTemplates, checkedTable{Table: t, Safety: certs})
}

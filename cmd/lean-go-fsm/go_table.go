package main

import (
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
	Safety []gotable.Certificate
}

func importGo(path, dest string) error {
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
	if err != nil {
		return err
	}
	return writeImport(dest, t.Module(), goTableTemplates, checkedTable{t, certs})
}

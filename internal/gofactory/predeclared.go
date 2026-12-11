package gofactory

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
)

// CheckPredeclaredTypes checks the meaning of predeclared type spellings used
// in recognized factory syntax. A type assertion on a package-defined "byte"
// can behave differently even when the caller supplies a real uint8.
//
// Include same-package build variants so that a model imported on one GOOS
// cannot silently acquire a different assertion type on another.
func (f *Factory) CheckPredeclaredTypes(uses map[string]token.Pos) error {
	if len(uses) == 0 {
		return nil
	}
	check := func(file *ast.File) error {
		for _, decl := range file.Decls {
			group, ok := decl.(*ast.GenDecl)
			if !ok || group.Tok != token.TYPE {
				continue
			}
			for _, item := range group.Specs {
				name := item.(*ast.TypeSpec).Name
				if use, ok := uses[name.Name]; ok {
					return fmt.Errorf("%s: %s: expected predeclared %s; shadowed by type at %s",
						f.Files.Position(use), f.Decl.Name.Name, name.Name, f.Files.Position(name.Pos()))
				}
			}
		}
		return nil
	}
	if err := check(f.file); err != nil {
		return err
	}

	// PositionFor with adjusted=false gives the physical path even when the
	// source contains //line directives.
	path := f.Files.PositionFor(f.file.Pos(), false).Filename
	dir, base := filepath.Dir(path), filepath.Base(path)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		name := e.Name()
		if name == base || e.IsDir() || !strings.HasSuffix(name, ".go") ||
			strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
			continue
		}
		file, err := parser.ParseFile(f.Files, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if file != nil && file.Name != nil && file.Name.Name != f.file.Name.Name {
			continue
		}
		if err != nil {
			return err
		}
		if err := check(file); err != nil {
			return err
		}
	}
	return nil
}

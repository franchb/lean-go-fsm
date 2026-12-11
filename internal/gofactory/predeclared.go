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

// CheckPredeclaredNames checks the meaning of predeclared identifiers used
// in recognized factory syntax. A type assertion on a package-defined "byte"
// can behave differently even when the caller supplies a real uint8.
//
// Include same-package build variants so that a model imported on one GOOS
// cannot silently acquire a different assertion type or selector error on another.
func (f *Factory) CheckPredeclaredNames(uses map[string]token.Pos) error {
	if len(uses) == 0 {
		return nil
	}
	// nil is also significant for a selector: a package may legally bind it to an error.
	checkName := func(name *ast.Ident, kind string) error {
		if use, ok := uses[name.Name]; ok {
			return fmt.Errorf("%s: %s: expected predeclared %s; shadowed by %s at %s",
				f.Files.Position(use), f.Decl.Name.Name, name.Name, kind, f.Files.Position(name.Pos()))
		}
		return nil
	}
	check := func(file *ast.File) error {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil {
					if err := checkName(d.Name, "function"); err != nil {
						return err
					}
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if err := checkName(s.Name, "type"); err != nil {
							return err
						}
					case *ast.ValueSpec:
						for _, name := range s.Names {
							if err := checkName(name, d.Tok.String()); err != nil {
								return err
							}
						}
					case *ast.ImportSpec:
						if file == f.file && s.Name != nil {
							if err := checkName(s.Name, "import"); err != nil {
								return err
							}
						}
					}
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

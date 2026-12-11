// Package gofactory locates declarations in a Go source file without executing it.
package gofactory

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strconv"
)

// PlainIdentifier matches names that can pass directly through the Lean DSL.
var PlainIdentifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

type Factory struct {
	file    *ast.File
	Files   *token.FileSet
	Decl    *ast.FuncDecl
	Package string
	Imports []*ast.ImportSpec
}

func Read(filename, factory, importPath, defaultName string) (*Factory, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filename, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	pkg := importName(file.Imports, importPath, defaultName)
	if pkg == "" || pkg == "." || pkg == "_" {
		return nil, fmt.Errorf("%s: expected a named import of %s", filename, importPath)
	}
	for _, decl := range file.Decls {
		f, ok := decl.(*ast.FuncDecl)
		if !ok || f.Recv != nil || f.Name.Name != factory {
			continue
		}
		return &Factory{file: file, Files: fset, Decl: f, Package: pkg, Imports: file.Imports}, nil
	}
	return nil, fmt.Errorf("%s: factory %q not found", filename, factory)
}

// ImportName returns the local name bound to the requested import, or an empty string.
func (f *Factory) ImportName(path, defaultName string) string {
	return importName(f.Imports, path, defaultName)
}

func importName(imports []*ast.ImportSpec, importPath, defaultName string) string {
	// Preserve the importer’s choice when a file imports a package under multiple names.
	for i := len(imports) - 1; i >= 0; i-- {
		spec := imports[i]
		path, _ := strconv.Unquote(spec.Path.Value)
		if path == importPath {
			if spec.Name != nil {
				return spec.Name.Name
			}
			return defaultName
		}
	}
	return ""
}

func Selected(expr ast.Expr, pkg, name string) bool {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	id, ok := sel.X.(*ast.Ident)
	return ok && id.Name == pkg && sel.Sel.Name == name
}

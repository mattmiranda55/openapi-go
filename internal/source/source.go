// Package source loads an application's packages with their syntax and type
// information, and indexes the declarations the adapters look up.
package source

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"golang.org/x/tools/go/packages"
)

type Program struct {
	Fset     *token.FileSet
	Packages map[string]*packages.Package
	Decls    map[*types.Func]*ast.FuncDecl
	DeclPkg  map[*ast.FuncDecl]*packages.Package
	Vars     map[*types.Var]VarInit
	docs     map[token.Pos]string
}

// VarInit is a package-level variable's initial value, for reading the
// values of a slice such as var Stages = []Stage{StageLead, ...}.
type VarInit struct {
	Expr ast.Expr
	Info *types.Info
}

// Load loads the packages matching patterns, "./..." when empty, from dir. It
// fails when any package has errors.
func Load(ctx context.Context, dir string, patterns []string) (*Program, error) {
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	cfg := &packages.Config{
		Context: ctx,
		Dir:     dir,
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax |
			packages.NeedTypes | packages.NeedTypesInfo | packages.NeedImports,
		Tests: false,
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("loading packages: %w", err)
	}

	var errs []error
	for _, pkg := range pkgs {
		for _, e := range pkg.Errors {
			errs = append(errs, e)
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("loading packages: %w", errors.Join(errs...))
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("loading packages: no packages match %s in %s", strings.Join(patterns, " "), dir)
	}

	p := &Program{
		Fset:     pkgs[0].Fset,
		Packages: map[string]*packages.Package{},
		Decls:    map[*types.Func]*ast.FuncDecl{},
		DeclPkg:  map[*ast.FuncDecl]*packages.Package{},
		Vars:     map[*types.Var]VarInit{},
		docs:     map[token.Pos]string{},
	}
	for _, pkg := range pkgs {
		p.Packages[pkg.PkgPath] = pkg
		for _, file := range pkg.Syntax {
			p.index(pkg, file)
		}
	}

	return p, nil
}

func (p *Program) index(pkg *packages.Package, file *ast.File) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func); ok {
				p.Decls[fn] = decl
				p.DeclPkg[decl] = pkg
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Names) == len(vs.Values) {
					for i, name := range vs.Names {
						if v, ok := pkg.TypesInfo.Defs[name].(*types.Var); ok {
							p.Vars[v] = VarInit{Expr: vs.Values[i], Info: pkg.TypesInfo}
						}
					}
				}
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				doc := ts.Doc
				if doc == nil && len(decl.Specs) == 1 {
					doc = decl.Doc
				}
				p.docs[ts.Name.Pos()] = DocText(doc, "")
				ast.Inspect(ts.Type, func(n ast.Node) bool {
					st, ok := n.(*ast.StructType)
					if !ok {
						return true
					}
					for _, field := range st.Fields.List {
						text := DocText(field.Doc, "")
						if text == "" {
							text = DocText(field.Comment, "")
						}
						for _, name := range field.Names {
							p.docs[name.Pos()] = text
						}
					}
					return true
				})
			}
		}
	}
}

// Doc returns the doc comment of a type or struct field declared in the
// loaded packages.
func (p *Program) Doc(obj types.Object) string {
	return p.docs[obj.Pos()]
}

// FuncByName finds a function from its qualified name, such as
// "app/handlers/contacts.Index".
func (p *Program) FuncByName(qualified string) (*types.Func, *ast.FuncDecl) {
	slash := strings.LastIndex(qualified, "/")
	dot := strings.Index(qualified[slash+1:], ".")
	if dot < 0 {
		return nil, nil
	}
	pkgPath, name := qualified[:slash+1+dot], qualified[slash+1+dot+1:]
	pkg, ok := p.Packages[pkgPath]
	if !ok {
		return nil, nil
	}
	fn, ok := pkg.Types.Scope().Lookup(name).(*types.Func)
	if !ok {
		return nil, nil
	}

	return fn, p.Decls[fn]
}

// Method finds the declaration of a method of t (or *t) by name.
func (p *Program) Method(t types.Type, name string) (*types.Func, *ast.FuncDecl) {
	obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, nil, name)
	fn, ok := obj.(*types.Func)
	if !ok {
		return nil, nil
	}
	fn = fn.Origin()

	return fn, p.Decls[fn]
}

func (p *Program) Info(decl *ast.FuncDecl) *types.Info {
	return p.DeclPkg[decl].TypesInfo
}

// DocText returns a comment group's text. When name is set, a leading
// "Name " is dropped, so "Archive moves a contact." reads "Moves a contact.".
func DocText(group *ast.CommentGroup, name string) string {
	if group == nil {
		return ""
	}
	text := strings.TrimSpace(group.Text())
	if name != "" {
		if rest, ok := strings.CutPrefix(text, name+" "); ok && rest != "" {
			text = strings.ToUpper(rest[:1]) + rest[1:]
		}
	}

	return text
}

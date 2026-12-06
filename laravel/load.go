package laravel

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

// program holds the application's loaded packages and indexes over them.
type program struct {
	fset     *token.FileSet
	packages map[string]*packages.Package
	decls    map[*types.Func]*ast.FuncDecl
	declPkg  map[*ast.FuncDecl]*packages.Package
	docs     map[token.Pos]string
	vars     map[*types.Var]varInit
}

// varInit is a package-level variable's initial value, for reading the
// values of a slice such as var Stages = []Stage{StageLead, ...}.
type varInit struct {
	Expr ast.Expr
	Info *types.Info
}

func load(ctx context.Context, dir string, patterns []string) (*program, error) {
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

	p := &program{
		fset:     pkgs[0].Fset,
		packages: map[string]*packages.Package{},
		decls:    map[*types.Func]*ast.FuncDecl{},
		declPkg:  map[*ast.FuncDecl]*packages.Package{},
		docs:     map[token.Pos]string{},
		vars:     map[*types.Var]varInit{},
	}
	for _, pkg := range pkgs {
		p.packages[pkg.PkgPath] = pkg
		for _, file := range pkg.Syntax {
			p.index(pkg, file)
		}
	}

	return p, nil
}

func (p *program) index(pkg *packages.Package, file *ast.File) {
	for _, decl := range file.Decls {
		switch decl := decl.(type) {
		case *ast.FuncDecl:
			if fn, ok := pkg.TypesInfo.Defs[decl.Name].(*types.Func); ok {
				p.decls[fn] = decl
				p.declPkg[decl] = pkg
			}
		case *ast.GenDecl:
			for _, spec := range decl.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Names) == len(vs.Values) {
					for i, name := range vs.Names {
						if v, ok := pkg.TypesInfo.Defs[name].(*types.Var); ok {
							p.vars[v] = varInit{Expr: vs.Values[i], Info: pkg.TypesInfo}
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
				p.docs[ts.Name.Pos()] = docText(doc, "")
				ast.Inspect(ts.Type, func(n ast.Node) bool {
					st, ok := n.(*ast.StructType)
					if !ok {
						return true
					}
					for _, field := range st.Fields.List {
						text := docText(field.Doc, "")
						if text == "" {
							text = docText(field.Comment, "")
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

// doc returns the doc comment of a type or struct field declared in the
// loaded packages.
func (p *program) doc(obj types.Object) string {
	return p.docs[obj.Pos()]
}

// funcByName finds a function from its qualified name, as web.Route.Handler
// gives it: "app/handlers/contacts.Index".
func (p *program) funcByName(qualified string) (*types.Func, *ast.FuncDecl) {
	slash := strings.LastIndex(qualified, "/")
	dot := strings.Index(qualified[slash+1:], ".")
	if dot < 0 {
		return nil, nil
	}
	pkgPath, name := qualified[:slash+1+dot], qualified[slash+1+dot+1:]
	pkg, ok := p.packages[pkgPath]
	if !ok {
		return nil, nil
	}
	fn, ok := pkg.Types.Scope().Lookup(name).(*types.Func)
	if !ok {
		return nil, nil
	}

	return fn, p.decls[fn]
}

// method finds the declaration of a method of t (or *t) by name.
func (p *program) method(t types.Type, name string) (*types.Func, *ast.FuncDecl) {
	obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, nil, name)
	fn, ok := obj.(*types.Func)
	if !ok {
		return nil, nil
	}
	fn = fn.Origin()

	return fn, p.decls[fn]
}

func (p *program) info(decl *ast.FuncDecl) *types.Info {
	return p.declPkg[decl].TypesInfo
}

// docText returns a comment group's text as one paragraph per blank-line
// separated block. When name is set, a leading "Name " is dropped, so
// "Archive moves a contact." reads "Moves a contact.".
func docText(group *ast.CommentGroup, name string) string {
	if group == nil {
		return ""
	}
	text := strings.TrimSpace(group.Text())
	if name != "" {
		if rest, ok := strings.CutPrefix(text, name+" "); ok {
			text = upperFirst(rest)
		}
	}

	return text
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}

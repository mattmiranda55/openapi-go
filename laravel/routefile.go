package laravel

import (
	"go/ast"
	"go/constant"
	"go/types"
	"slices"

	"golang.org/x/tools/go/types/typeutil"

	"github.com/mattmiranda55/openapi-go/adapter"
	"github.com/mattmiranda55/openapi-go/internal/source"
)

const pkgRouting = "go.laravel.com/routing"

// A registration is one route registered in the source, with the middleware
// expressions that apply to it. web.Route.Middleware names only the
// middleware's type, so arguments such as a scope list come from here.
type registration struct {
	Handler    string
	Middleware []middlewareExpr
}

type middlewareExpr struct {
	Expr ast.Expr
	Info *types.Info
}

// Name returns the middleware's type as web.Route.Middleware writes it.
func (m middlewareExpr) Name() string {
	t := m.Info.TypeOf(m.Expr)
	if t == nil {
		return ""
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}

	return types.TypeString(t, nil)
}

// Strings returns the constant strings among the middleware's arguments or
// composite literal fields.
func (m middlewareExpr) Strings() []string {
	var out []string
	var walk func(e ast.Expr)
	walk = func(e ast.Expr) {
		if tv, ok := m.Info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
			out = append(out, constant.StringVal(tv.Value))
			return
		}
		switch e := ast.Unparen(e).(type) {
		case *ast.CallExpr:
			for _, arg := range e.Args {
				walk(arg)
			}
		case *ast.CompositeLit:
			for _, el := range e.Elts {
				walk(el)
			}
		case *ast.KeyValueExpr:
			walk(e.Value)
		}
	}
	walk(m.Expr)

	return out
}

type routeScanner struct {
	info    *types.Info
	defs    map[types.Object]ast.Expr
	groups  map[types.Object]*ast.CallExpr
	extra   map[*ast.CallExpr][]middlewareExpr
	results []registration
}

func scanRoutes(p *source.Program) []registration {
	var all []registration
	for _, path := range slices.Sorted(mapsKeys(p.Packages)) {
		pkg := p.Packages[path]
		s := &routeScanner{
			info:   pkg.TypesInfo,
			defs:   map[types.Object]ast.Expr{},
			groups: map[types.Object]*ast.CallExpr{},
			extra:  map[*ast.CallExpr][]middlewareExpr{},
		}
		for _, file := range pkg.Syntax {
			s.index(file)
		}
		for _, file := range pkg.Syntax {
			s.collect(file)
		}
		all = append(all, s.results...)
	}

	return all
}

// index records where each local router variable comes from: its defining
// expression, or the Group call whose function receives it.
func (s *routeScanner) index(file *ast.File) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) != len(n.Rhs) {
				return true
			}
			for i, lhs := range n.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok {
					continue
				}
				if obj := s.info.Defs[id]; obj != nil {
					s.defs[obj] = n.Rhs[i]
				}
			}
		case *ast.ValueSpec:
			if len(n.Names) != len(n.Values) {
				return true
			}
			for i, id := range n.Names {
				if obj := s.info.Defs[id]; obj != nil {
					s.defs[obj] = n.Values[i]
				}
			}
		case *ast.CallExpr:
			if s.method(n, "Router") != "Group" || len(n.Args) != 1 {
				return true
			}
			lit, ok := n.Args[0].(*ast.FuncLit)
			if !ok {
				return true
			}
			for _, field := range lit.Type.Params.List {
				for _, id := range field.Names {
					if obj := s.info.Defs[id]; obj != nil {
						s.groups[obj] = n
					}
				}
			}
		}
		return true
	})
}

func (s *routeScanner) collect(file *ast.File) {
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || s.method(call, "Route") != "Middleware" {
			return true
		}
		if reg := s.registrationBelow(call); reg != nil {
			s.extra[reg] = append(s.extra[reg], s.wrap(call.Args)...)
		}
		return true
	})

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		name := s.method(call, "Router")
		var handlers []ast.Expr
		switch name {
		case "Get", "Post", "Put", "Patch", "Delete", "Options", "Match", "Any":
			if len(call.Args) > 0 {
				handlers = []ast.Expr{call.Args[len(call.Args)-1]}
			}
		case "Resource", "Singleton":
			if len(call.Args) == 2 {
				if lit, ok := ast.Unparen(call.Args[1]).(*ast.CompositeLit); ok {
					for _, el := range lit.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok {
							handlers = append(handlers, kv.Value)
						}
					}
				}
			}
		default:
			return true
		}
		receiver := call.Fun.(*ast.SelectorExpr).X
		mws := append(s.routerMiddleware(receiver, 0), s.extra[call]...)
		for _, h := range handlers {
			if fn := s.funcOf(h); fn != "" {
				s.results = append(s.results, registration{Handler: fn, Middleware: mws})
			}
		}
		return true
	})
}

// routerMiddleware follows a router expression back to its root and returns
// the middleware added along the way, outermost first.
func (s *routeScanner) routerMiddleware(e ast.Expr, depth int) []middlewareExpr {
	if depth > 32 {
		return nil
	}
	switch e := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		name := s.method(e, "Router")
		if name == "" {
			return nil
		}
		below := s.routerMiddleware(e.Fun.(*ast.SelectorExpr).X, depth+1)
		if name == "Middleware" {
			return append(below, s.wrap(e.Args)...)
		}
		return below
	case *ast.Ident:
		obj := s.info.Uses[e]
		if def, ok := s.defs[obj]; ok {
			return s.routerMiddleware(def, depth+1)
		}
		if group, ok := s.groups[obj]; ok {
			return s.routerMiddleware(group.Fun.(*ast.SelectorExpr).X, depth+1)
		}
	}

	return nil
}

// registrationBelow walks down a chain of *routing.Route method calls, such
// as .Name(...).Middleware(...), to the call that registered the route.
func (s *routeScanner) registrationBelow(call *ast.CallExpr) *ast.CallExpr {
	for {
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return nil
		}
		inner, ok := ast.Unparen(sel.X).(*ast.CallExpr)
		if !ok {
			return nil
		}
		switch s.method(inner, "Router") {
		case "Get", "Post", "Put", "Patch", "Delete", "Options", "Match", "Any":
			return inner
		}
		if s.method(inner, "Route") == "" {
			return nil
		}
		call = inner
	}
}

// method returns the name of the routing method call calls when its
// receiver is the routing type named recv, or "".
func (s *routeScanner) method(call *ast.CallExpr, recv string) string {
	fn, ok := typeutil.Callee(s.info, call).(*types.Func)
	if !ok {
		return ""
	}
	sig := fn.Signature()
	if sig.Recv() == nil {
		return ""
	}
	t := sig.Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != pkgRouting || n.Obj().Name() != recv {
		return ""
	}

	return fn.Name()
}

func (s *routeScanner) wrap(args []ast.Expr) []middlewareExpr {
	out := make([]middlewareExpr, len(args))
	for i, arg := range args {
		out[i] = middlewareExpr{Expr: arg, Info: s.info}
	}

	return out
}

// funcOf returns the qualified name of a handler expression that names a
// function, as web.Route.Handler writes it.
func (s *routeScanner) funcOf(e ast.Expr) string {
	var id *ast.Ident
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	default:
		return ""
	}
	fn, ok := s.info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Signature().Recv() != nil {
		return ""
	}

	return fn.Pkg().Path() + "." + fn.Name()
}

// scopesFor returns the string arguments of the middleware named name that
// the source applies to a route's handler.
func scopesFor(regs []registration, handler, name string) []string {
	var scopes []string
	for _, reg := range regs {
		if reg.Handler != handler {
			continue
		}
		for _, m := range reg.Middleware {
			if adapter.Match(name, m.Name()) {
				for _, scope := range m.Strings() {
					if !slices.Contains(scopes, scope) {
						scopes = append(scopes, scope)
					}
				}
			}
		}
	}

	return scopes
}

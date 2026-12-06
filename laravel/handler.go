package laravel

import (
	"go/ast"
	"go/constant"
	"go/types"
	"net/http"

	"golang.org/x/tools/go/types/typeutil"

	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/schema"
)

// A ruleSource is a rule.Field call, with the type info of its package.
type ruleSource struct {
	Call *ast.CallExpr
	Info *types.Info
}

type success struct {
	Status      int
	ContentType string
	Schema      *openapi.Schema
}

// analysis collects what a handler reads and how it can answer.
type analysis struct {
	g *generator

	body       types.Type
	bodyRaw    bool
	bodyRules  []ruleSource
	query      types.Type
	queryRules []ruleSource

	models    map[string]types.Type
	ints      map[string]bool
	errors    map[int]bool
	successes []success
	paginator string
	pageParam string

	scanned  map[*ast.FuncDecl]bool
	returned map[*ast.FuncDecl]bool
}

func (g *generator) analyze(decl *ast.FuncDecl) *analysis {
	a := &analysis{
		g:        g,
		models:   map[string]types.Type{},
		ints:     map[string]bool{},
		errors:   map[int]bool{},
		scanned:  map[*ast.FuncDecl]bool{},
		returned: map[*ast.FuncDecl]bool{},
	}
	a.function(decl, nil, nil, true, 0)

	// A form's own Authorize and Rules methods can load models and refuse
	// the request too.
	for _, t := range []types.Type{a.body, a.query} {
		if t == nil {
			continue
		}
		for _, name := range []string{"Authorize", "Rules"} {
			if _, m := g.prog.method(t, name); m != nil {
				a.function(m, nil, nil, false, 1)
			}
		}
	}

	return a
}

// function reads decl's calls, and its returns when returns is set. params
// and args substitute a generic function's type parameters.
func (a *analysis) function(decl *ast.FuncDecl, params *types.TypeParamList, args []types.Type, returns bool, depth int) {
	if decl.Body == nil || depth > 4 {
		return
	}
	seen := a.scanned
	if returns {
		seen = a.returned
	}
	if seen[decl] && params == nil {
		return
	}
	seen[decl] = true

	ctx := &scope{info: a.g.prog.info(decl), params: params, args: args, depth: depth}
	ast.Inspect(decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			ast.Inspect(n.Body, func(n ast.Node) bool {
				a.node(ctx, n)
				return true
			})
			return false
		case *ast.ReturnStmt:
			if returns && len(n.Results) == 1 {
				a.response(ctx, n.Results[0])
			}
		}
		a.node(ctx, n)
		return true
	})
}

type scope struct {
	info   *types.Info
	params *types.TypeParamList
	args   []types.Type
	depth  int
}

func (s *scope) typeOf(e ast.Expr) types.Type {
	t := s.info.TypeOf(e)
	if t == nil {
		return nil
	}

	return subst(t, s.params, s.args)
}

func (s *scope) constant(e ast.Expr) constant.Value {
	if tv, ok := s.info.Types[e]; ok {
		return tv.Value
	}

	return nil
}

func (s *scope) str(e ast.Expr) string {
	if v := s.constant(e); v != nil && v.Kind() == constant.String {
		return constant.StringVal(v)
	}

	return ""
}

func (s *scope) status(e ast.Expr) int {
	if v := s.constant(e); v != nil {
		if n, ok := constant.Int64Val(v); ok {
			return int(n)
		}
	}

	return 0
}

// call describes a call's callee: its key, such as "go.laravel.com/web.JSON"
// or "go.laravel.com/web.Request.Validate", and its type arguments.
type call struct {
	fn       *types.Func
	key      string
	typeArgs []types.Type
}

func (s *scope) callee(c *ast.CallExpr) (call, bool) {
	fn, ok := typeutil.Callee(s.info, c).(*types.Func)
	if !ok {
		return call{}, false
	}
	out := call{fn: fn.Origin(), key: funcKey(fn)}

	fun := ast.Unparen(c.Fun)
	switch f := fun.(type) {
	case *ast.IndexExpr:
		fun = f.X
	case *ast.IndexListExpr:
		fun = f.X
	}
	var id *ast.Ident
	switch f := fun.(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	}
	if id != nil {
		if inst, ok := s.info.Instances[id]; ok {
			for i := range inst.TypeArgs.Len() {
				out.typeArgs = append(out.typeArgs, subst(inst.TypeArgs.At(i), s.params, s.args))
			}
		}
	}

	return out, true
}

func (c call) typeArg(i int) types.Type {
	if i < len(c.typeArgs) {
		return c.typeArgs[i]
	}

	return nil
}

// funcKey names a function or method by package path, receiver type and
// name, as in "go.laravel.com/web.Request.Validate".
func funcKey(fn *types.Func) string {
	fn = fn.Origin()
	pkg := ""
	if fn.Pkg() != nil {
		pkg = fn.Pkg().Path() + "."
	}
	if recv := fn.Signature().Recv(); recv != nil {
		t := recv.Type()
		if p, ok := t.(*types.Pointer); ok {
			t = p.Elem()
		}
		if n, ok := t.(*types.Named); ok {
			return pkg + n.Obj().Name() + "." + fn.Name()
		}
	}

	return pkg + fn.Name()
}

func (a *analysis) node(s *scope, n ast.Node) {
	switch n := n.(type) {
	case *ast.CallExpr:
		a.call(s, n)
	case *ast.CompositeLit:
		if schema.QualifiedName(s.typeOf(n)) == pkgWeb+".Error" {
			for _, el := range n.Elts {
				if kv, ok := el.(*ast.KeyValueExpr); ok {
					if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Status" {
						if status := s.status(kv.Value); status != 0 {
							a.errors[status] = true
						}
					}
				}
			}
		}
	}
}

func (a *analysis) call(s *scope, c *ast.CallExpr) {
	callee, ok := s.callee(c)
	if !ok {
		return
	}
	arg := func(i int) ast.Expr {
		if i < len(c.Args) {
			return c.Args[i]
		}
		return nil
	}
	elem := func(i int) types.Type {
		if e := arg(i); e != nil {
			if p, ok := types.Unalias(s.typeOf(e)).(*types.Pointer); ok {
				return p.Elem()
			}
		}
		return nil
	}
	inline := func(from int) []ruleSource {
		var rules []ruleSource
		for _, e := range c.Args[min(from, len(c.Args)):] {
			if rc, ok := ast.Unparen(e).(*ast.CallExpr); ok {
				rules = append(rules, ruleSource{Call: rc, Info: s.info})
			}
		}
		return rules
	}

	switch callee.key {
	case pkgWeb + ".Request.Validate", pkgWeb + ".Request.ValidateIn":
		a.body = callee.typeArg(0)
		a.errors[http.StatusUnprocessableEntity] = true
	case pkgWeb + ".Request.ValidateInto":
		a.body, a.bodyRules = elem(0), inline(1)
		a.errors[http.StatusUnprocessableEntity] = true
	case pkgWeb + ".Request.ValidateInInto":
		a.body, a.bodyRules = elem(1), inline(2)
		a.errors[http.StatusUnprocessableEntity] = true
	case pkgWeb + ".Request.Bind":
		a.body = callee.typeArg(0)
		a.errors[http.StatusUnprocessableEntity] = true
	case pkgWeb + ".Request.BindInto":
		a.body = elem(0)
		a.errors[http.StatusUnprocessableEntity] = true
	case pkgWeb + ".Request.JSON":
		a.body, a.bodyRaw = callee.typeArg(0), true
		a.errors[http.StatusBadRequest] = true
	case pkgWeb + ".Request.JSONInto":
		a.body, a.bodyRaw = elem(0), true
		a.errors[http.StatusBadRequest] = true
	case pkgWeb + ".Request.Query":
		a.query = callee.typeArg(0)
	case pkgWeb + ".Request.QueryInto":
		a.query, a.queryRules = elem(0), inline(1)
	case pkgModel + ".FromRoute":
		if name := s.str(arg(1)); name != "" && callee.typeArg(0) != nil {
			a.models[name] = callee.typeArg(0)
		}
		a.errors[http.StatusNotFound] = true
	case pkgModel + ".Builder.FromRoute":
		if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok {
			recv := types.Unalias(s.typeOf(sel.X))
			if p, ok := recv.(*types.Pointer); ok {
				recv = types.Unalias(p.Elem())
			}
			if n, ok := recv.(*types.Named); ok && n.TypeArgs().Len() > 0 {
				if name := s.str(arg(1)); name != "" {
					a.models[name] = n.TypeArgs().At(0)
				}
			}
		}
		a.errors[http.StatusNotFound] = true
	case pkgWeb + ".Request.PathInt":
		if name := s.str(arg(0)); name != "" {
			a.ints[name] = true
		}
		a.errors[http.StatusNotFound] = true
	case pkgWeb + ".Request.Page":
		if a.pageParam == "" {
			a.pageParam = "page"
		}
	case pkgWeb + ".Request.PageNamed":
		if name := s.str(arg(0)); name != "" {
			a.pageParam = name
		}
	case pkgWeb + ".Abort", pkgWeb + ".Abortf", pkgWeb + ".Errorf":
		if status := s.status(arg(0)); status != 0 {
			a.errors[status] = true
		}
	case pkgWeb + ".Invalid", pkgWeb + ".InvalidErrors":
		a.errors[http.StatusUnprocessableEntity] = true
	case pkgAuth + ".Allow", pkgAuth + ".Deny", pkgAuth + ".Authorize":
		a.errors[http.StatusForbidden] = true
	case pkgAuth + ".Authenticated":
		a.errors[http.StatusUnauthorized] = true
	default:
		switch callee.fn.Name() {
		case "CursorPaginate":
			if isLaravel(callee.fn) {
				a.paginator = "cursor"
			}
		case "Paginate", "SimplePaginate":
			if isLaravel(callee.fn) {
				a.paginator = "page"
			}
		}
		if decl := a.g.prog.decls[callee.fn]; decl != nil {
			a.function(decl, callee.fn.Signature().TypeParams(), callee.typeArgs, false, s.depth+1)
		}
	}
}

func isLaravel(fn *types.Func) bool {
	return fn.Pkg() != nil && (fn.Pkg().Path() == pkgModel || fn.Pkg().Path() == pkgDB)
}

// response reads one returned *web.Response expression.
func (a *analysis) response(s *scope, e ast.Expr) {
	status := 0
	for {
		c, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return
		}
		callee, ok := s.callee(c)
		if !ok {
			return
		}
		if callee.fn.Signature().Recv() != nil && funcKey(callee.fn) == pkgWeb+".Response."+callee.fn.Name() {
			if callee.fn.Name() == "WithStatus" && len(c.Args) == 1 && status == 0 {
				status = s.status(c.Args[0])
			}
			e = c.Fun.(*ast.SelectorExpr).X
			continue
		}
		a.responseCall(s, c, callee, status)
		return
	}
}

func (a *analysis) responseCall(s *scope, c *ast.CallExpr, callee call, status int) {
	or := func(n int) int {
		if status != 0 {
			return status
		}
		return n
	}
	add := func(code int, contentType string, sch *openapi.Schema) {
		a.successes = append(a.successes, success{Status: code, ContentType: contentType, Schema: sch})
	}
	argSchema := func() *openapi.Schema {
		if len(c.Args) == 0 {
			return &openapi.Schema{}
		}
		return a.valueSchema(s, c.Args[0])
	}

	for _, helper := range a.g.cfg.Responses {
		if helper.Func != callee.key {
			continue
		}
		body := argSchema()
		if helper.Wrap != "" {
			body = openapi.Object(helper.Wrap, body).WithRequired()
		}
		add(or(helper.Status), "application/json", body)
		return
	}

	switch callee.key {
	case pkgWeb + ".JSON":
		add(or(http.StatusOK), "application/json", argSchema())
	case pkgWeb + ".Created":
		add(or(http.StatusCreated), "application/json", argSchema())
	case pkgWeb + ".NoContent":
		add(or(http.StatusNoContent), "", nil)
	case pkgWeb + ".Text", pkgWeb + ".Stream":
		add(or(http.StatusOK), "text/plain", openapi.Type("string"))
	case pkgWeb + ".HTML", pkgWeb + ".View":
		add(or(http.StatusOK), "text/html", openapi.Type("string"))
	case pkgWeb + ".StreamJSON":
		add(or(http.StatusOK), "application/json", openapi.Type("array"))
	case pkgWeb + ".Download", pkgWeb + ".File", pkgWeb + ".Attachment", pkgWeb + ".StreamDownload",
		pkgWeb + ".DiskFile", pkgWeb + ".DiskDownload":
		add(or(http.StatusOK), "application/octet-stream", &openapi.Schema{Type: openapi.Types{"string"}, Format: "binary"})
	case pkgWeb + ".Redirect", pkgWeb + ".RedirectRoute", pkgWeb + ".Back":
		add(or(http.StatusFound), "", nil)
	case pkgWeb + ".Fail", pkgWeb + ".Abort", pkgWeb + ".Abortf", pkgWeb + ".Invalid", pkgWeb + ".InvalidErrors":
	default:
		if decl := a.g.prog.decls[callee.fn]; decl != nil {
			a.function(decl, callee.fn.Signature().TypeParams(), callee.typeArgs, true, s.depth+1)
		}
	}
}

// valueSchema describes a value a response encodes. A top-level pointer
// isn't nullable, since handlers return the address of a loaded model. A
// map literal with constant keys becomes an object with those properties.
func (a *analysis) valueSchema(s *scope, e ast.Expr) *openapi.Schema {
	if lit, ok := ast.Unparen(e).(*ast.CompositeLit); ok {
		if _, isMap := types.Unalias(s.typeOf(lit)).Underlying().(*types.Map); isMap {
			obj := openapi.Type("object")
			obj.Properties = &openapi.Properties{}
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					return a.g.schemas.Schema(s.typeOf(lit))
				}
				key := s.str(kv.Key)
				if key == "" {
					return a.g.schemas.Schema(s.typeOf(lit))
				}
				obj.Properties.Set(key, a.valueSchema(s, kv.Value))
			}
			return obj.WithRequired()
		}
	}

	t := s.typeOf(e)
	if t == nil {
		return &openapi.Schema{}
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}

	return a.g.schemas.Schema(t)
}

package router

import (
	"go/ast"
	"go/constant"
	"go/types"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/tools/go/types/typeutil"

	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/schema"
)

// A param is one path, query, header or form value a handler reads.
type param struct {
	in       string
	name     string
	schema   *openapi.Schema
	required bool
}

// A binding is a struct a handler decodes part of the request into.
type binding struct {
	in  string
	t   types.Type
	tag string
}

// A reply is one response a handler can write.
type reply struct {
	status int
	ctype  string
	schema *openapi.Schema
}

type analysis struct {
	g      *generator
	method string

	params   []*param
	byKey    map[string]*param
	bindings []binding
	replies  []reply
	fwErrors map[int]bool

	active map[*ast.BlockStmt]bool
}

// A frame is a function body being read. env binds a helper's parameters to
// the caller's arguments, so a status or body passed in reads as its value.
type frame struct {
	info  *types.Info
	env   map[*types.Var]value
	defs  map[*types.Var]ast.Expr
	depth int
}

type value struct {
	expr ast.Expr
	f    *frame
}

// state is what earlier statements in a block set: a status from
// w.WriteHeader or fiber's c.Status, and a content type.
type state struct {
	status int
	ctype  string
}

func (g *generator) analyze(h handler, method string) *analysis {
	a := &analysis{
		g:        g,
		method:   method,
		byKey:    map[string]*param{},
		fwErrors: map[int]bool{},
		active:   map[*ast.BlockStmt]bool{},
	}
	f := &frame{info: h.info, defs: collectDefs(h.body, h.info)}
	a.block(h.body, f, state{})

	return a
}

func collectDefs(body ast.Node, info *types.Info) map[*types.Var]ast.Expr {
	defs := map[*types.Var]ast.Expr{}
	count := map[*types.Var]int{}
	note := func(lhs, rhs ast.Expr) {
		id, ok := lhs.(*ast.Ident)
		if !ok {
			return
		}
		v, ok := info.ObjectOf(id).(*types.Var)
		if !ok {
			return
		}
		count[v]++
		if rhs != nil {
			defs[v] = rhs
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range n.Lhs {
				var rhs ast.Expr
				if len(n.Lhs) == len(n.Rhs) {
					rhs = n.Rhs[i]
				} else if i == 0 {
					rhs = n.Rhs[0]
				}
				note(lhs, rhs)
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				var rhs ast.Expr
				if len(n.Values) == len(n.Names) {
					rhs = n.Values[i]
				} else if i == 0 && len(n.Values) == 1 {
					rhs = n.Values[0]
				}
				note(name, rhs)
			}
		}
		return true
	})
	for v, c := range count {
		if c > 1 {
			delete(defs, v)
		}
	}

	return defs
}

// resolve follows a variable to the expression it holds: a helper's
// parameter to the caller's argument, or a local set once to its value.
func (f *frame) resolve(e ast.Expr) (ast.Expr, *frame) {
	for range 8 {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok {
			break
		}
		v, ok := f.info.Uses[id].(*types.Var)
		if !ok {
			break
		}
		if val, ok := f.env[v]; ok {
			e, f = val.expr, val.f
			continue
		}
		if d, ok := f.defs[v]; ok {
			e = d
			continue
		}
		break
	}

	return ast.Unparen(e), f
}

func (f *frame) constant(e ast.Expr) constant.Value {
	if e == nil {
		return nil
	}
	e, f = f.resolve(e)
	if tv, ok := f.info.Types[e]; ok {
		return tv.Value
	}

	return nil
}

func (f *frame) str(e ast.Expr) (string, bool) {
	if v := f.constant(e); v != nil && v.Kind() == constant.String {
		return constant.StringVal(v), true
	}

	return "", false
}

func (f *frame) status(e ast.Expr) int {
	if v := f.constant(e); v != nil {
		if n, ok := constant.Int64Val(constant.ToInt(v)); ok {
			return int(n)
		}
	}

	return 0
}

func (f *frame) typeOf(e ast.Expr) types.Type {
	orig := f.info.TypeOf(e)
	r, rf := f.resolve(e)
	if t := rf.info.TypeOf(r); t != nil {
		if _, tuple := t.(*types.Tuple); !tuple {
			return t
		}
	}

	return orig
}

func (a *analysis) block(b *ast.BlockStmt, f *frame, st state) {
	a.stmts(b.List, f, &st)
}

func (a *analysis) stmts(list []ast.Stmt, f *frame, st *state) {
	for _, s := range list {
		a.stmt(s, f, st)
	}
}

func (a *analysis) stmt(s ast.Stmt, f *frame, st *state) {
	switch s := s.(type) {
	case *ast.BlockStmt:
		a.block(s, f, *st)
	case *ast.IfStmt:
		if s.Init != nil {
			a.stmt(s.Init, f, st)
		}
		a.expr(s.Cond, f, st)
		a.block(s.Body, f, *st)
		if s.Else != nil {
			c := *st
			a.stmt(s.Else, f, &c)
		}
	case *ast.ForStmt:
		if s.Init != nil {
			a.stmt(s.Init, f, st)
		}
		if s.Cond != nil {
			a.expr(s.Cond, f, st)
		}
		a.block(s.Body, f, *st)
	case *ast.RangeStmt:
		a.expr(s.X, f, st)
		a.block(s.Body, f, *st)
	case *ast.SwitchStmt:
		if s.Init != nil {
			a.stmt(s.Init, f, st)
		}
		if s.Tag != nil {
			a.expr(s.Tag, f, st)
		}
		a.clauses(s.Body, f, st)
	case *ast.TypeSwitchStmt:
		if s.Init != nil {
			a.stmt(s.Init, f, st)
		}
		a.stmt(s.Assign, f, st)
		a.clauses(s.Body, f, st)
	case *ast.SelectStmt:
		for _, cc := range s.Body.List {
			cl := cc.(*ast.CommClause)
			c := *st
			if cl.Comm != nil {
				a.stmt(cl.Comm, f, &c)
			}
			a.stmts(cl.Body, f, &c)
		}
	case *ast.LabeledStmt:
		a.stmt(s.Stmt, f, st)
	default:
		a.expr(s, f, st)
	}
}

func (a *analysis) clauses(body *ast.BlockStmt, f *frame, st *state) {
	for _, cc := range body.List {
		cl := cc.(*ast.CaseClause)
		for _, e := range cl.List {
			a.expr(e, f, st)
		}
		c := *st
		a.stmts(cl.Body, f, &c)
	}
}

func (a *analysis) expr(n ast.Node, f *frame, st *state) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			a.block(n.Body, f, *st)
			return false
		case *ast.CallExpr:
			a.call(n, f, st)
		case *ast.Ident:
			a.errorVar(n, f)
		}
		return true
	})
}

// errorVar notes a framework's error value, such as echo.ErrNotFound.
func (a *analysis) errorVar(id *ast.Ident, f *frame) {
	v, ok := f.info.Uses[id].(*types.Var)
	if !ok || v.Pkg() == nil {
		return
	}
	switch v.Pkg().Path() {
	case pkgEcho4, pkgEcho5, pkgFiber2, pkgFiber3:
	default:
		return
	}
	name, ok := strings.CutPrefix(v.Name(), "Err")
	if !ok || v.Parent() != v.Pkg().Scope() {
		return
	}
	if status, ok := statusByName[name]; ok {
		a.fwErrors[status] = true
	}
}

type call struct {
	c        *ast.CallExpr
	fn       *types.Func
	key      string
	typeArgs []types.Type
	f        *frame
}

func (c call) arg(i int) ast.Expr {
	if i >= 0 && i < len(c.c.Args) {
		return c.c.Args[i]
	}

	return nil
}

func (c call) recv() ast.Expr {
	if sel, ok := ast.Unparen(c.c.Fun).(*ast.SelectorExpr); ok {
		return sel.X
	}

	return nil
}

func (f *frame) callee(c *ast.CallExpr) (call, bool) {
	fn, ok := typeutil.Callee(f.info, c).(*types.Func)
	if !ok {
		return call{}, false
	}
	out := call{c: c, fn: fn.Origin(), key: funcKey(fn), f: f}
	fun := ast.Unparen(c.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = x.X
	case *ast.IndexListExpr:
		fun = x.X
	}
	var id *ast.Ident
	switch x := fun.(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	}
	if id != nil {
		if inst, ok := f.info.Instances[id]; ok {
			for i := range inst.TypeArgs.Len() {
				out.typeArgs = append(out.typeArgs, inst.TypeArgs.At(i))
			}
		}
	}

	return out, true
}

func (a *analysis) call(c *ast.CallExpr, f *frame, st *state) {
	k, ok := f.callee(c)
	if !ok {
		return
	}
	if a.read(k, nil) || a.bind(k) || a.refine(k) || a.output(k, st) {
		return
	}
	switch k.key {
	case pkgEcho4 + ".NewHTTPError", pkgEcho5 + ".NewHTTPError",
		pkgFiber2 + ".NewError", pkgFiber3 + ".NewError", pkgFiber3 + ".NewErrorf":
		if status := f.status(k.arg(0)); status != 0 {
			a.fwErrors[status] = true
		}
		return
	}
	a.recurse(k, st)
}

// recurse reads a helper the handler calls when the helper can read the
// request or write the response.
func (a *analysis) recurse(k call, st *state) {
	decl := a.g.prog.Decls[k.fn]
	if decl == nil || decl.Body == nil || k.f.depth >= 4 || a.active[decl.Body] || !a.g.touches(decl) {
		return
	}
	a.active[decl.Body] = true
	defer delete(a.active, decl.Body)

	info := a.g.prog.Info(decl)
	f := &frame{info: info, env: map[*types.Var]value{}, defs: a.g.defs(decl), depth: k.f.depth + 1}
	sig := k.fn.Signature()
	i := 0
	for _, field := range decl.Type.Params.List {
		for _, name := range field.Names {
			v, ok := info.Defs[name].(*types.Var)
			last := i == sig.Params().Len()-1
			if ok && i < len(k.c.Args) && !(sig.Variadic() && last) {
				f.env[v] = value{k.c.Args[i], k.f}
			}
			i++
		}
		if len(field.Names) == 0 {
			i++
		}
	}
	a.block(decl.Body, f, *st)
}

func (g *generator) touches(decl *ast.FuncDecl) bool {
	if v, ok := g.touched[decl]; ok {
		return v
	}
	info := g.prog.Info(decl)
	result := false
	for _, field := range decl.Type.Params.List {
		if contextTypes[schema.QualifiedName(info.TypeOf(field.Type))] {
			result = true
		}
	}
	if !result {
		ast.Inspect(decl.Body, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || result {
				return !result
			}
			obj := info.Uses[id]
			if obj == nil || obj.Pkg() == nil {
				return true
			}
			switch obj.Pkg().Path() {
			case pkgEcho4, pkgEcho5, pkgFiber2, pkgFiber3:
				if strings.HasPrefix(obj.Name(), "Err") || obj.Name() == "NewHTTPError" || strings.HasPrefix(obj.Name(), "NewError") {
					result = true
				}
			}
			return true
		})
	}
	g.touched[decl] = result

	return result
}

func (g *generator) defs(decl *ast.FuncDecl) map[*types.Var]ast.Expr {
	if d, ok := g.defsCache[decl]; ok {
		return d
	}
	d := collectDefs(decl.Body, g.prog.Info(decl))
	g.defsCache[decl] = d

	return d
}

// A getter reads one named value from the request.
type getter struct {
	in   string
	name int
	def  int
	of   string
}

var getters = func() map[string]getter {
	m := map[string]getter{}
	add := func(prefix string, g getter, names ...string) {
		for _, n := range names {
			m[prefix+n] = g
		}
	}

	gin := pkgGin + ".Context."
	add(gin, getter{"path", 0, -1, ""}, "Param")
	add(gin, getter{"query", 0, -1, ""}, "Query", "GetQuery")
	add(gin, getter{"query", 0, 1, ""}, "DefaultQuery")
	add(gin, getter{"query", 0, -1, "array"}, "QueryArray", "GetQueryArray")
	add(gin, getter{"form", 0, -1, ""}, "PostForm", "GetPostForm")
	add(gin, getter{"form", 0, 1, ""}, "DefaultPostForm")
	add(gin, getter{"form", 0, -1, "array"}, "PostFormArray", "GetPostFormArray")
	add(gin, getter{"form", 0, -1, "file"}, "FormFile")
	add(gin, getter{"header", 0, -1, ""}, "GetHeader")

	for _, pkg := range []string{pkgEcho4, pkgEcho5} {
		ctx := pkg + ".Context."
		add(ctx, getter{"path", 0, -1, ""}, "Param")
		add(ctx, getter{"path", 0, 1, ""}, "ParamOr")
		add(ctx, getter{"query", 0, -1, ""}, "QueryParam")
		add(ctx, getter{"query", 0, 1, ""}, "QueryParamOr")
		add(ctx, getter{"form", 0, -1, ""}, "FormValue")
		add(ctx, getter{"form", 0, 1, ""}, "FormValueOr")
		add(ctx, getter{"form", 0, -1, "file"}, "FormFile")
		fn := pkg + "."
		add(fn, getter{"path", 1, -1, "type"}, "PathParam")
		add(fn, getter{"path", 1, 2, "type"}, "PathParamOr")
		add(fn, getter{"query", 1, -1, "type"}, "QueryParam")
		add(fn, getter{"query", 1, 2, "type"}, "QueryParamOr")
		add(fn, getter{"query", 1, -1, "types"}, "QueryParams")
		add(fn, getter{"form", 1, -1, "type"}, "FormParam", "FormValue")
		add(fn, getter{"form", 1, 2, "type"}, "FormParamOr", "FormValueOr")
	}

	for _, pkg := range []string{pkgFiber2, pkgFiber3} {
		ctx := pkg + ".Ctx."
		add(ctx, getter{"path", 0, 1, ""}, "Params")
		add(ctx, getter{"path", 0, 1, "integer"}, "ParamsInt")
		add(ctx, getter{"query", 0, 1, ""}, "Query")
		add(ctx, getter{"query", 0, 1, "integer"}, "QueryInt")
		add(ctx, getter{"query", 0, 1, "boolean"}, "QueryBool")
		add(ctx, getter{"query", 0, 1, "number"}, "QueryFloat")
		add(ctx, getter{"form", 0, 1, ""}, "FormValue")
		add(ctx, getter{"form", 0, -1, "file"}, "FormFile")
		add(ctx, getter{"header", 0, 1, ""}, "Get")
	}
	add(pkgFiber3+".", getter{"path", 1, 2, "type"}, "Params")
	add(pkgFiber3+".", getter{"query", 1, 2, "type"}, "Query")
	add(pkgFiber3+".", getter{"header", 1, 2, "type"}, "GetReqHeader")

	add(pkgChi+".", getter{"path", 1, -1, ""}, "URLParam", "URLParamFromCtx")

	req := pkgHTTP + ".Request."
	add(req, getter{"path", 0, -1, ""}, "PathValue")
	add(req, getter{"form?", 0, -1, ""}, "FormValue")
	add(req, getter{"form", 0, -1, ""}, "PostFormValue")
	add(req, getter{"form", 0, -1, "file"}, "FormFile")

	return m
}()

// read records a value the handler reads by name. schema, when set, is a
// type a conversion such as strconv.Atoi gives it.
func (a *analysis) read(k call, override *openapi.Schema) bool {
	g, ok := getters[k.key]
	switch {
	case ok:
	case k.key == "net/url.Values.Get" && a.isQuery(k):
		g = getter{"query", 0, -1, ""}
	case k.key == pkgHTTP+".Header.Get" && a.isRequestHeader(k):
		g = getter{"header", 0, -1, ""}
	default:
		return false
	}
	name, ok := k.f.str(k.arg(g.name))
	if !ok {
		return true
	}
	in := g.in
	if in == "form?" {
		in = "form"
		if a.method == http.MethodGet || a.method == http.MethodHead || a.method == http.MethodDelete {
			in = "query"
		}
	}
	if in == "path" {
		name = wildcardName(name)
	}

	s := override
	if s == nil {
		switch g.of {
		case "integer":
			s = &openapi.Schema{Type: openapi.Types{"integer"}, Format: "int64"}
		case "boolean", "number":
			s = openapi.Type(g.of)
		case "array":
			s = &openapi.Schema{Type: openapi.Types{"array"}, Items: openapi.Type("string")}
		case "file":
			s = binary()
		case "type", "types":
			s = openapi.Type("string")
			if len(k.typeArgs) > 0 {
				s = a.g.schemas.Schema(k.typeArgs[0])
			}
			if g.of == "types" {
				s = &openapi.Schema{Type: openapi.Types{"array"}, Items: s}
			}
		default:
			s = openapi.Type("string")
		}
	}
	if g.def >= 0 {
		if v := k.f.constant(k.arg(g.def)); v != nil {
			c := *s
			c.Default = schema.Value(v)
			if def, ok := c.Default.(string); ok {
				c.Default = convertDefault(def, s)
			}
			s = &c
		}
	}
	a.param(in, name, s, override != nil)

	return true
}

func binary() *openapi.Schema {
	return &openapi.Schema{Type: openapi.Types{"string"}, Format: "binary"}
}

func (a *analysis) param(in, name string, s *openapi.Schema, replace bool) {
	key := in + ":" + name
	if p, ok := a.byKey[key]; ok {
		if replace {
			if def, ok := p.schema.Default.(string); ok && s.Default == nil {
				c := *s
				c.Default = convertDefault(def, s)
				s = &c
			}
			p.schema = s
		}
		return
	}
	p := &param{in: in, name: name, schema: s, required: in == "path"}
	a.byKey[key] = p
	a.params = append(a.params, p)
}

func convertDefault(def string, s *openapi.Schema) any {
	switch {
	case s.Is("integer"):
		if n, err := strconv.ParseInt(def, 10, 64); err == nil {
			return n
		}
	case s.Is("number"):
		if n, err := strconv.ParseFloat(def, 64); err == nil {
			return n
		}
	case s.Is("boolean"):
		if b, err := strconv.ParseBool(def); err == nil {
			return b
		}
	case s.Is("string"):
		return def
	}

	return nil
}

// wildcardName names the value a bare "*" or "+" path segment captures.
func wildcardName(name string) string {
	if name == "*" || name == "+" {
		return "wildcard"
	}

	return name
}

func (a *analysis) isQuery(k call) bool {
	e, f := k.f.resolve(k.recv())
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	inner, ok := f.callee(c)

	return ok && inner.key == "net/url.URL.Query"
}

func (a *analysis) isRequestHeader(k call) bool {
	e, f := k.f.resolve(k.recv())
	sel, ok := e.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Header" {
		return false
	}

	return schema.QualifiedName(f.typeOf(sel.X)) == pkgHTTP+".Request"
}

// refine reads a conversion of a value the handler reads, such as
// strconv.Atoi(c.Param("id")), as that value's type.
func (a *analysis) refine(k call) bool {
	var s *openapi.Schema
	switch k.key {
	case "strconv.Atoi", "strconv.ParseInt":
		s = &openapi.Schema{Type: openapi.Types{"integer"}, Format: "int64"}
	case "strconv.ParseUint":
		s = &openapi.Schema{Type: openapi.Types{"integer"}, Format: "int64", Minimum: openapi.Float(0)}
	case "strconv.ParseFloat":
		s = &openapi.Schema{Type: openapi.Types{"number"}, Format: "double"}
	case "strconv.ParseBool":
		s = openapi.Type("boolean")
	case "github.com/google/uuid.Parse", "github.com/google/uuid.MustParse":
		s = &openapi.Schema{Type: openapi.Types{"string"}, Format: "uuid"}
	default:
		return false
	}
	e, f := k.f.resolve(k.arg(0))
	if c, ok := e.(*ast.CallExpr); ok {
		if inner, ok := f.callee(c); ok {
			a.read(inner, s)
		}
	}

	return false
}

// A bindSpec is a call that decodes the request into a struct.
type bindSpec struct {
	target int
	in     string
	tag    string
	fails  bool
}

var binds = func() map[string]bindSpec {
	m := map[string]bindSpec{}
	gin := pkgGin + ".Context."
	for name, b := range map[string]bindSpec{
		"BindJSON":               {0, "json", "", true},
		"ShouldBindJSON":         {0, "json", "", false},
		"ShouldBindBodyWithJSON": {0, "json", "", false},
		"Bind":                   {0, "auto", "form", true},
		"ShouldBind":             {0, "auto", "form", false},
		"BindQuery":              {0, "query", "form", true},
		"ShouldBindQuery":        {0, "query", "form", false},
		"BindUri":                {0, "path", "uri", true},
		"ShouldBindUri":          {0, "path", "uri", false},
		"BindHeader":             {0, "header", "header", true},
		"ShouldBindHeader":       {0, "header", "header", false},
		"BindXML":                {0, "xml", "", true},
		"ShouldBindXML":          {0, "xml", "", false},
		"BindYAML":               {0, "yaml", "", true},
		"ShouldBindYAML":         {0, "yaml", "", false},
		"BindTOML":               {0, "toml", "", true},
		"ShouldBindTOML":         {0, "toml", "", false},
		"MustBindWith":           {0, "with", "", true},
		"ShouldBindWith":         {0, "with", "", false},
		"ShouldBindBodyWith":     {0, "with", "", false},
	} {
		m[gin+name] = b
	}

	for _, pkg := range []string{pkgEcho4, pkgEcho5} {
		m[pkg+".Context.Bind"] = bindSpec{0, "echo", "", true}
	}
	m[pkgEcho4+".DefaultBinder.BindBody"] = bindSpec{1, "json", "", true}
	m[pkgEcho4+".DefaultBinder.BindQueryParams"] = bindSpec{1, "query", "query", true}
	m[pkgEcho4+".DefaultBinder.BindPathParams"] = bindSpec{1, "path", "param", true}
	m[pkgEcho4+".DefaultBinder.BindHeaders"] = bindSpec{1, "header", "header", true}
	m[pkgEcho5+".BindBody"] = bindSpec{1, "json", "", true}
	m[pkgEcho5+".BindQueryParams"] = bindSpec{1, "query", "query", true}
	m[pkgEcho5+".BindPathValues"] = bindSpec{1, "path", "param", true}
	m[pkgEcho5+".BindHeaders"] = bindSpec{1, "header", "header", true}

	m[pkgFiber2+".Ctx.BodyParser"] = bindSpec{0, "auto", "form", false}
	m[pkgFiber2+".Ctx.QueryParser"] = bindSpec{0, "query", "query", false}
	m[pkgFiber2+".Ctx.ParamsParser"] = bindSpec{0, "path", "params", false}
	m[pkgFiber2+".Ctx.ReqHeaderParser"] = bindSpec{0, "header", "reqHeader", false}

	b3 := pkgFiber3 + ".Bind."
	m[b3+"Body"] = bindSpec{0, "auto", "form", false}
	m[b3+"JSON"] = bindSpec{0, "json", "", false}
	m[b3+"XML"] = bindSpec{0, "xml", "", false}
	m[b3+"Form"] = bindSpec{0, "form", "form", false}
	m[b3+"Query"] = bindSpec{0, "query", "query", false}
	m[b3+"URI"] = bindSpec{0, "path", "uri", false}
	m[b3+"Header"] = bindSpec{0, "header", "header", false}
	m[b3+"All"] = bindSpec{0, "all", "", false}

	return m
}()

var bodyTypes = map[string]string{
	"json": "application/json",
	"xml":  "application/xml",
	"yaml": "application/yaml",
	"toml": "application/toml",
}

var ginBindings = map[string]bindSpec{
	"JSON":          {in: "json"},
	"XML":           {in: "xml"},
	"YAML":          {in: "yaml"},
	"TOML":          {in: "toml"},
	"Query":         {in: "query", tag: "form"},
	"Form":          {in: "auto", tag: "form"},
	"FormPost":      {in: "form", tag: "form"},
	"FormMultipart": {in: "form", tag: "form"},
	"Header":        {in: "header", tag: "header"},
}

func (a *analysis) bind(k call) bool {
	if k.key == "encoding/json.Decoder.Decode" {
		if a.decodesRequest(k) {
			a.addBinding(binding{in: "json", t: elem(k.f.typeOf(k.arg(0)))})
		}
		return true
	}
	b, ok := binds[k.key]
	if !ok {
		return false
	}
	t := elem(k.f.typeOf(k.arg(b.target)))
	if t == nil {
		return true
	}
	if b.in == "with" {
		e, _ := k.f.resolve(k.arg(1))
		sel, ok := e.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		spec, ok := ginBindings[sel.Sel.Name]
		if !ok {
			return true
		}
		spec.fails = b.fails
		b = spec
	}
	if b.fails {
		switch {
		case strings.HasPrefix(k.key, pkgGin):
			a.replies = append(a.replies, reply{status: http.StatusBadRequest})
		default:
			a.fwErrors[http.StatusBadRequest] = true
		}
	}

	switch b.in {
	case "auto":
		if a.method == http.MethodGet || a.method == http.MethodHead {
			a.addBinding(binding{in: "query", t: t, tag: b.tag})
		} else if hasTag(t, "json") || !hasTag(t, b.tag) {
			a.addBinding(binding{in: "json", t: t})
		} else {
			a.addBinding(binding{in: "form", t: t, tag: b.tag})
		}
	case "echo":
		a.addBinding(binding{in: "path", t: t, tag: "param"})
		if a.method == http.MethodGet || a.method == http.MethodDelete || a.method == http.MethodHead {
			a.addBinding(binding{in: "query", t: t, tag: "query"})
		} else {
			a.addBinding(binding{in: "json", t: t})
		}
	case "all":
		a.addBinding(binding{in: "path", t: t, tag: "uri"})
		a.addBinding(binding{in: "query", t: t, tag: "query"})
		a.addBinding(binding{in: "header", t: t, tag: "header"})
		if a.method != http.MethodGet && a.method != http.MethodHead {
			a.addBinding(binding{in: "json", t: t})
		}
	default:
		a.addBinding(binding{in: b.in, t: t, tag: b.tag})
	}

	return true
}

func (a *analysis) addBinding(b binding) {
	if b.t != nil {
		a.bindings = append(a.bindings, b)
	}
}

func elem(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return p.Elem()
	}

	return nil
}

// decodesRequest reports whether a json.Decoder reads the request body, as
// in json.NewDecoder(r.Body) or json.NewDecoder(http.MaxBytesReader(...)).
func (a *analysis) decodesRequest(k call) bool {
	e, f := k.f.resolve(k.recv())
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	ctor, ok := f.callee(c)
	if !ok || ctor.key != "encoding/json.NewDecoder" {
		return false
	}
	src, sf := f.resolve(ctor.arg(0))
	if rc, ok := src.(*ast.CallExpr); ok {
		if inner, ok := sf.callee(rc); ok && inner.key == pkgHTTP+".MaxBytesReader" {
			src, sf = sf.resolve(inner.arg(1))
		}
	}
	sel, ok := src.(*ast.SelectorExpr)

	return ok && sel.Sel.Name == "Body" && schema.QualifiedName(sf.typeOf(sel.X)) == pkgHTTP+".Request"
}

// An outputSpec is a call that writes a response.
type outputSpec struct {
	status   int
	def      int
	body     int
	ctype    string
	ctypeArg int
	form     string
}

const (
	formValue  = "value"
	formText   = "text"
	formBinary = "binary"
	formAny    = "any"
)

var outputs = func() map[string]outputSpec {
	m := map[string]outputSpec{}
	add := func(prefix string, o outputSpec, names ...string) {
		for _, n := range names {
			m[prefix+n] = o
		}
	}
	json, octet := "application/json", "application/octet-stream"

	gin := pkgGin + ".Context."
	add(gin, outputSpec{0, 0, 1, json, -1, formValue}, "JSON", "IndentedJSON", "SecureJSON", "PureJSON", "AsciiJSON", "AbortWithStatusJSON")
	add(gin, outputSpec{0, 0, 1, "application/javascript", -1, formValue}, "JSONP")
	add(gin, outputSpec{0, 0, 1, "application/xml", -1, formValue}, "XML")
	add(gin, outputSpec{0, 0, 1, "application/yaml", -1, formValue}, "YAML")
	add(gin, outputSpec{0, 0, 1, "application/toml", -1, formValue}, "TOML")
	add(gin, outputSpec{0, 0, -1, "text/plain", -1, formText}, "String")
	add(gin, outputSpec{0, 0, -1, "text/html", -1, formText}, "HTML")
	add(gin, outputSpec{0, 0, -1, "", -1, ""}, "Redirect", "Status", "AbortWithStatus", "AbortWithError")
	add(gin, outputSpec{0, 0, -1, octet, 1, formBinary}, "Data")
	add(gin, outputSpec{0, 0, -1, octet, 2, formBinary}, "DataFromReader")
	add(gin, outputSpec{-1, 200, -1, octet, -1, formBinary}, "File", "FileAttachment", "FileFromFS")

	for _, pkg := range []string{pkgEcho4, pkgEcho5} {
		ctx := pkg + ".Context."
		add(ctx, outputSpec{0, 0, 1, json, -1, formValue}, "JSON", "JSONPretty")
		add(ctx, outputSpec{0, 0, 1, "application/xml", -1, formValue}, "XML", "XMLPretty")
		add(ctx, outputSpec{0, 0, -1, json, -1, formAny}, "JSONBlob")
		add(ctx, outputSpec{0, 0, -1, "application/xml", -1, formAny}, "XMLBlob")
		add(ctx, outputSpec{0, 0, 2, "application/javascript", -1, formValue}, "JSONP")
		add(ctx, outputSpec{0, 0, -1, "text/plain", -1, formText}, "String")
		add(ctx, outputSpec{0, 0, -1, "text/html", -1, formText}, "HTML", "HTMLBlob", "Render")
		add(ctx, outputSpec{0, 0, -1, octet, 1, formBinary}, "Blob", "Stream")
		add(ctx, outputSpec{0, 0, -1, "", -1, ""}, "NoContent", "Redirect")
		add(ctx, outputSpec{-1, 200, -1, octet, -1, formBinary}, "File", "Attachment", "Inline")
	}

	for _, pkg := range []string{pkgFiber2, pkgFiber3} {
		ctx := pkg + ".Ctx."
		add(ctx, outputSpec{-1, 200, 0, json, -1, formValue}, "JSON")
		add(ctx, outputSpec{-1, 200, 0, "application/xml", -1, formValue}, "XML")
		add(ctx, outputSpec{-1, 200, 0, "application/javascript", -1, formValue}, "JSONP")
		add(ctx, outputSpec{-1, 200, -1, "text/plain", -1, formText}, "SendString")
		add(ctx, outputSpec{-1, 200, -1, octet, -1, formBinary}, "Send", "SendFile", "Download", "SendStream")
		add(ctx, outputSpec{0, 0, -1, "text/plain", -1, formText}, "SendStatus")
		add(ctx, outputSpec{-1, 200, -1, "text/html", -1, formText}, "Render")
		add(ctx, outputSpec{-1, 204, -1, "", -1, ""}, "NoContent")
	}
	m[pkgFiber2+".Ctx.Redirect"] = outputSpec{1, 302, -1, "", -1, ""}
	add(pkgFiber3+".Redirect.", outputSpec{-1, 303, -1, "", -1, ""}, "To", "Route", "Back")

	add(pkgHTTP+".", outputSpec{2, 0, -1, "text/plain", -1, formText}, "Error")
	add(pkgHTTP+".", outputSpec{3, 0, -1, "", -1, ""}, "Redirect")
	add(pkgHTTP+".", outputSpec{-1, 200, -1, octet, -1, formBinary}, "ServeFile", "ServeFileFS", "ServeContent")

	add(pkgRender+".", outputSpec{-1, 200, 2, json, -1, formValue}, "JSON", "Render", "RenderList")
	add(pkgRender+".", outputSpec{-1, 200, -1, "text/plain", -1, formText}, "PlainText")
	add(pkgRender+".", outputSpec{-1, 200, -1, "text/html", -1, formText}, "HTML")
	add(pkgRender+".", outputSpec{-1, 200, -1, octet, -1, formBinary}, "Data")

	return m
}()

func (a *analysis) output(k call, st *state) bool {
	switch k.key {
	case pkgHTTP + ".NotFound":
		a.reply(http.StatusNotFound, "text/plain", openapi.Type("string"))
		return true
	case pkgRender + ".NoContent":
		a.reply(http.StatusNoContent, "", nil)
		return true
	case pkgRender + ".Status":
		if s := k.f.status(k.arg(1)); s != 0 {
			st.status = s
		}
		return true
	case pkgHTTP + ".ResponseWriter.WriteHeader":
		if s := k.f.status(k.arg(0)); s != 0 {
			st.status = s
			a.reply(s, "", nil)
		}
		return true
	case pkgFiber2 + ".Ctx.Status", pkgFiber3 + ".Ctx.Status":
		if s := k.f.status(k.arg(0)); s != 0 {
			st.status = s
		}
		return true
	case pkgHTTP + ".Header.Set", pkgFiber2 + ".Ctx.Set", pkgFiber3 + ".Ctx.Set":
		if name, ok := k.f.str(k.arg(0)); ok && strings.EqualFold(name, "Content-Type") {
			if v, ok := k.f.str(k.arg(1)); ok {
				st.ctype, _, _ = strings.Cut(v, ";")
			}
		}
		return true
	case "encoding/json.Encoder.Encode":
		if a.encodesResponse(k) {
			a.reply(current(st, 200), or(st.ctype, "application/json"), a.valueSchema(k.arg(0), k.f))
		}
		return true
	case pkgHTTP + ".ResponseWriter.Write":
		e, f := k.f.resolve(k.arg(0))
		if c, ok := e.(*ast.CallExpr); ok {
			if m, ok := f.callee(c); ok && (m.key == "encoding/json.Marshal" || m.key == "encoding/json.MarshalIndent") {
				a.reply(current(st, 200), or(st.ctype, "application/json"), a.valueSchema(m.arg(0), f))
				return true
			}
		}
		a.reply(current(st, 200), or(st.ctype, "text/plain"), openapi.Type("string"))
		return true
	case "fmt.Fprint", "fmt.Fprintf", "fmt.Fprintln", "io.WriteString":
		if schema.QualifiedName(k.f.typeOf(k.arg(0))) == pkgHTTP+".ResponseWriter" {
			a.reply(current(st, 200), or(st.ctype, "text/plain"), openapi.Type("string"))
		}
		return true
	}

	o, ok := outputs[k.key]
	if !ok {
		return false
	}
	status := 0
	if o.status >= 0 {
		status = k.f.status(k.arg(o.status))
	} else {
		status = chainStatus(k)
	}
	if status == 0 && (o.status < 0 || k.arg(o.status) == nil) {
		status = current(st, o.def)
	}
	if status == 0 {
		return true
	}

	ctype := o.ctype
	if o.ctypeArg >= 0 {
		if v, ok := k.f.str(k.arg(o.ctypeArg)); ok {
			ctype, _, _ = strings.Cut(v, ";")
		}
	}
	if st.ctype != "" && o.form != "" && o.form != formValue {
		ctype = st.ctype
	}
	var s *openapi.Schema
	switch o.form {
	case formValue:
		s = a.valueSchema(k.arg(o.body), k.f)
	case formText:
		s = openapi.Type("string")
	case formBinary:
		s = binary()
	case formAny:
		s = &openapi.Schema{}
	}
	a.reply(status, ctype, s)

	return true
}

func current(st *state, def int) int {
	if st.status != 0 {
		return st.status
	}

	return def
}

func or(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// chainStatus reads a status set earlier in a chain, as in
// c.Status(201).JSON(user) or c.Redirect().Status(301).To("/").
func chainStatus(k call) int {
	e := k.recv()
	for range 4 {
		c, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			return 0
		}
		inner, ok := k.f.callee(c)
		if !ok {
			return 0
		}
		if inner.fn.Name() == "Status" && len(c.Args) == 1 {
			return k.f.status(c.Args[0])
		}
		e = inner.recv()
	}

	return 0
}

func (a *analysis) encodesResponse(k call) bool {
	e, f := k.f.resolve(k.recv())
	c, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	ctor, ok := f.callee(c)

	return ok && ctor.key == "encoding/json.NewEncoder" && schema.QualifiedName(f.typeOf(ctor.arg(0))) == pkgHTTP+".ResponseWriter"
}

func (a *analysis) reply(status int, ctype string, s *openapi.Schema) {
	a.replies = append(a.replies, reply{status: status, ctype: ctype, schema: s})
}

// valueSchema describes a value a response encodes. A map literal with
// constant keys, such as gin.H{"data": users}, becomes an object with those
// properties.
func (a *analysis) valueSchema(e ast.Expr, f *frame) *openapi.Schema {
	if e == nil {
		return &openapi.Schema{}
	}
	r, rf := f.resolve(e)
	if lit, ok := r.(*ast.CompositeLit); ok {
		if _, isMap := types.Unalias(rf.typeOf(lit)).Underlying().(*types.Map); isMap {
			obj := openapi.Type("object")
			obj.Properties = &openapi.Properties{}
			for _, el := range lit.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					return a.g.schemas.Schema(rf.typeOf(lit))
				}
				key, ok := rf.str(kv.Key)
				if !ok {
					return a.g.schemas.Schema(rf.typeOf(lit))
				}
				obj.Properties.Set(key, a.valueSchema(kv.Value, rf))
			}
			return obj.WithRequired()
		}
	}

	t := f.typeOf(e)
	if t == nil {
		return &openapi.Schema{}
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}

	return a.g.schemas.Schema(t)
}

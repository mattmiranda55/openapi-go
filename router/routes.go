package router

import (
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/types/typeutil"

	"github.com/mattmiranda55/openapi-go/internal/source"
	"github.com/mattmiranda55/openapi-go/schema"
)

// A ref is an expression assigned to a variable or field. result picks one
// value of a call that returns several.
type ref struct {
	expr   ast.Expr
	info   *types.Info
	result int
}

type site struct {
	call *ast.CallExpr
	info *types.Info
}

// paramPos locates a function parameter, for following a router passed in as
// an argument back to its callers.
type paramPos struct {
	fn    *types.Func
	lit   *ast.FuncLit
	index int
}

// index records, across the whole program, what flows where: assignments,
// call sites and parameters.
type index struct {
	prog    *source.Program
	sites   []site
	assigns map[types.Object][]ref
	callers map[*types.Func][]site
	litCall map[*ast.FuncLit]site
	params  map[*types.Var]paramPos
}

func newIndex(prog *source.Program) *index {
	x := &index{
		prog:    prog,
		assigns: map[types.Object][]ref{},
		callers: map[*types.Func][]site{},
		litCall: map[*ast.FuncLit]site{},
		params:  map[*types.Var]paramPos{},
	}
	paths := make([]string, 0, len(prog.Packages))
	for path := range prog.Packages {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		pkg := prog.Packages[path]
		for _, file := range pkg.Syntax {
			x.file(file, pkg.TypesInfo)
		}
	}

	return x
}

func (x *index) file(file *ast.File, info *types.Info) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			if fn, ok := info.Defs[n.Name].(*types.Func); ok {
				x.paramsOf(n.Type, info, paramPos{fn: fn})
			}
		case *ast.FuncLit:
			x.paramsOf(n.Type, info, paramPos{lit: n})
		case *ast.AssignStmt:
			if len(n.Lhs) == len(n.Rhs) {
				for i := range n.Lhs {
					x.assign(n.Lhs[i], ref{n.Rhs[i], info, 0}, info)
				}
			} else if len(n.Rhs) == 1 {
				for i := range n.Lhs {
					x.assign(n.Lhs[i], ref{n.Rhs[0], info, i}, info)
				}
			}
		case *ast.ValueSpec:
			for i, name := range n.Names {
				if len(n.Values) == len(n.Names) {
					x.assign(name, ref{n.Values[i], info, 0}, info)
				} else if len(n.Values) == 1 {
					x.assign(name, ref{n.Values[0], info, i}, info)
				}
			}
		case *ast.CompositeLit:
			for _, el := range n.Elts {
				kv, ok := el.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				if id, ok := kv.Key.(*ast.Ident); ok {
					if v, ok := info.Uses[id].(*types.Var); ok && v.IsField() {
						x.assigns[v] = append(x.assigns[v], ref{kv.Value, info, 0})
					}
				}
			}
		case *ast.CallExpr:
			s := site{n, info}
			x.sites = append(x.sites, s)
			if fn, ok := typeutil.Callee(info, n).(*types.Func); ok {
				x.callers[fn.Origin()] = append(x.callers[fn.Origin()], s)
			}
			for _, arg := range n.Args {
				if lit, ok := ast.Unparen(arg).(*ast.FuncLit); ok {
					x.litCall[lit] = s
				}
			}
		}
		return true
	})
}

func (x *index) paramsOf(ft *ast.FuncType, info *types.Info, pos paramPos) {
	i := 0
	for _, field := range ft.Params.List {
		if len(field.Names) == 0 {
			i++
			continue
		}
		for _, name := range field.Names {
			if v, ok := info.Defs[name].(*types.Var); ok {
				p := pos
				p.index = i
				x.params[v] = p
			}
			i++
		}
	}
}

func (x *index) assign(lhs ast.Expr, r ref, info *types.Info) {
	if obj := objectOf(lhs, info); obj != nil {
		x.assigns[obj] = append(x.assigns[obj], r)
	}
}

func objectOf(e ast.Expr, info *types.Info) types.Object {
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		return info.ObjectOf(e)
	case *ast.SelectorExpr:
		if sel, ok := info.Selections[e]; ok {
			return sel.Obj()
		}
		return info.Uses[e.Sel]
	}

	return nil
}

func callee(info *types.Info, c *ast.CallExpr) *types.Func {
	fn, _ := typeutil.Callee(info, c).(*types.Func)

	return fn
}

// returns lists a function body's return statements, leaving out those of
// function literals inside it.
func returns(body *ast.BlockStmt) []*ast.ReturnStmt {
	var out []*ast.ReturnStmt
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			out = append(out, n)
		}
		return true
	})

	return out
}

// str reads a constant string, following a variable that's assigned once.
func (x *index) str(e ast.Expr, info *types.Info) (string, bool) {
	for range 4 {
		if tv, ok := info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
			return constant.StringVal(tv.Value), true
		}
		v, ok := objectOf(e, info).(*types.Var)
		if !ok || len(x.assigns[v]) != 1 {
			return "", false
		}
		r := x.assigns[v][0]
		e, info = r.expr, r.info
	}

	return "", false
}

// A step is a call that derives a router from another: a group, a chi With,
// or the router passed to a chi or fiber Route callback.
type step struct {
	call *ast.CallExpr
	info *types.Info
	op   op
}

// An origin is where a router value comes from: the constructor call that
// made it and the steps taken from there. root is nil for net/http's
// DefaultServeMux.
type origin struct {
	root  *ast.CallExpr
	steps []step
}

func rootKey(root *ast.CallExpr) string {
	if root == nil {
		return "default"
	}

	return strconv.Itoa(int(root.Pos()))
}

func (o origin) key(n int) string {
	k := rootKey(o.root)
	for _, s := range o.steps[:n] {
		k += "/" + strconv.Itoa(int(s.call.Pos()))
	}

	return k
}

type visit map[any]bool

// origins follows a router expression back to the constructors it came from.
func (x *index) origins(e ast.Expr, info *types.Info, result int, seen visit) []origin {
	e = ast.Unparen(e)
	if seen[e] || len(seen) > 64 {
		return nil
	}
	seen[e] = true
	defer delete(seen, e)

	switch e := e.(type) {
	case *ast.CallExpr:
		fn := callee(info, e)
		if fn == nil {
			return nil
		}
		if _, ok := isCtor(fn); ok {
			return []origin{{root: e}}
		}
		if _, o, ok := lookup(fn); ok && (o.kind == kindGroup || o.kind == kindWith) {
			sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr)
			if !ok {
				return nil
			}
			var out []origin
			for _, base := range x.origins(sel.X, info, 0, seen) {
				base.steps = append(slices.Clip(base.steps), step{e, info, o})
				out = append(out, base)
			}
			return out
		}
		decl := x.prog.Decls[fn.Origin()]
		if decl == nil || decl.Body == nil {
			return nil
		}
		var out []origin
		for _, r := range returns(decl.Body) {
			if result < len(r.Results) {
				out = append(out, x.origins(r.Results[result], x.prog.Info(decl), 0, seen)...)
			}
		}
		return out
	case *ast.Ident, *ast.SelectorExpr:
		v, ok := objectOf(e, info).(*types.Var)
		if !ok || seen[v] {
			return nil
		}
		if v.Pkg() != nil && v.Pkg().Path() == pkgHTTP && v.Name() == "DefaultServeMux" {
			return []origin{{}}
		}
		seen[v] = true
		defer delete(seen, v)
		var out []origin
		if p, ok := x.params[v]; ok {
			out = append(out, x.paramOrigins(p, seen)...)
		}
		for _, r := range x.assigns[v] {
			out = append(out, x.origins(r.expr, r.info, r.result, seen)...)
		}
		return out
	}

	return nil
}

func (x *index) paramOrigins(p paramPos, seen visit) []origin {
	var out []origin
	if p.fn != nil {
		for _, s := range x.callers[p.fn.Origin()] {
			if p.index < len(s.call.Args) {
				out = append(out, x.origins(s.call.Args[p.index], s.info, 0, seen)...)
			}
		}
		return out
	}
	s, ok := x.litCall[p.lit]
	if !ok {
		return nil
	}
	fn := callee(s.info, s.call)
	if fn == nil {
		return nil
	}
	_, o, ok := lookup(fn)
	if !ok || o.kind != kindCallback {
		return nil
	}
	sel, ok := ast.Unparen(s.call.Fun).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	for _, base := range x.origins(sel.X, s.info, 0, seen) {
		base.steps = append(slices.Clip(base.steps), step{s.call, s.info, o})
		out = append(out, base)
	}

	return out
}

// mwRef is a middleware expression as written at its registration.
type mwRef struct {
	expr ast.Expr
	info *types.Info
}

type mount struct {
	parent ast.Expr
	info   *types.Info
	prefix string
	mw     []mwRef
}

// A chain is the prefix and middleware a router adds to its routes.
type chain struct {
	prefix string
	mw     []mwRef
}

// A route is one registration, with a single method and its full path in
// the framework's own syntax.
type route struct {
	fw      *framework
	method  string
	raw     string
	handler ast.Expr
	info    *types.Info
	mw      []mwRef
	pos     string
}

type discovery struct {
	*index
	mounts map[string][]mount
	uses   map[string][]mwRef
	wraps  map[string][]mwRef
	warn   func(format string, args ...any)
}

func discover(prog *source.Program, warn func(string, ...any)) (*discovery, []route) {
	d := &discovery{
		index:  newIndex(prog),
		mounts: map[string][]mount{},
		uses:   map[string][]mwRef{},
		wraps:  map[string][]mwRef{},
		warn:   warn,
	}
	for _, s := range d.sites {
		fn := callee(s.info, s.call)
		if fn == nil {
			continue
		}
		if fw, o, ok := lookup(fn); ok {
			switch o.kind {
			case kindUse:
				d.use(s, fw)
			case kindMount:
				d.mount(s, s.call.Args[o.path], s.call.Args[o.path+1:])
			case kindPattern:
				d.patternMount(s, fn, o)
			}
			continue
		}
		d.wrap(s, fn)
	}

	var routes []route
	for _, s := range d.sites {
		routes = append(routes, d.register(s)...)
	}

	return d, routes
}

func refs(exprs []ast.Expr, info *types.Info) []mwRef {
	out := make([]mwRef, 0, len(exprs))
	for _, e := range exprs {
		out = append(out, mwRef{e, info})
	}

	return out
}

func (d *discovery) receiver(s site) ast.Expr {
	if sel, ok := ast.Unparen(s.call.Fun).(*ast.SelectorExpr); ok {
		return sel.X
	}

	return nil
}

func (d *discovery) use(s site, fw *framework) {
	recv := d.receiver(s)
	if recv == nil {
		return
	}
	args := s.call.Args
	if fw.name == "fiber" && len(args) == 2 && isFiberApp(s.info.TypeOf(args[1])) {
		d.mount(s, args[0], args[1:])
		return
	}
	var mw []mwRef
	for _, arg := range args {
		if _, ok := d.str(arg, s.info); ok {
			continue
		}
		mw = append(mw, mwRef{arg, s.info})
	}
	for _, o := range d.origins(recv, s.info, 0, visit{}) {
		key := o.key(len(o.steps))
		d.uses[key] = append(d.uses[key], mw...)
	}
}

func isFiberApp(t types.Type) bool {
	q := schema.QualifiedName(t)

	return q == pkgFiber2+".App" || q == pkgFiber3+".App"
}

// mount records a router served under a prefix of another: chi's Mount,
// fiber's Mount and Use(prefix, app), or a net/http sub-mux.
func (d *discovery) mount(s site, prefixArg ast.Expr, rest []ast.Expr) {
	if len(rest) == 0 {
		return
	}
	prefix, ok := d.str(prefixArg, s.info)
	if !ok {
		d.warn("%s: skipping a mount whose prefix isn't a constant", d.pos(s.call))
		return
	}
	child, mw, strip := d.unwrapRouter(rest[0], s.info)
	if strip != "" {
		prefix = strip
	}
	d.addMount(s, d.receiver(s), prefix, child, mw)
}

// addMount records child as served by parent, a nil parent meaning net/http's
// DefaultServeMux.
func (d *discovery) addMount(s site, parent ast.Expr, prefix string, child ast.Expr, mw []mwRef) {
	for _, o := range d.origins(child, s.info, 0, visit{}) {
		if len(o.steps) > 0 {
			continue
		}
		key := rootKey(o.root)
		d.mounts[key] = append(d.mounts[key], mount{parent: parent, info: s.info, prefix: prefix, mw: mw})
	}
}

// patternMount handles mux.Handle("/api/", http.StripPrefix("/api", sub)) and
// the like, where a pattern without a method serves another router.
func (d *discovery) patternMount(s site, fn *types.Func, o op) {
	args := s.call.Args
	if len(args) < o.path+2 {
		return
	}
	pattern, ok := d.str(args[o.path], s.info)
	if !ok {
		return
	}
	if method, _ := splitPattern(pattern); method != "" {
		return
	}
	child, mw, strip := d.unwrapRouter(args[o.path+1], s.info)
	var parent ast.Expr
	if recvName(fn) != "" {
		parent = d.receiver(s)
	}
	d.addMount(s, parent, strip, child, mw)
}

// unwrapRouter peels http.StripPrefix and the application's own middleware
// off a handler that serves a router.
func (d *discovery) unwrapRouter(e ast.Expr, info *types.Info) (ast.Expr, []mwRef, string) {
	var mw []mwRef
	strip := ""
	for range 8 {
		c, ok := ast.Unparen(e).(*ast.CallExpr)
		if !ok {
			break
		}
		fn := callee(info, c)
		if fn == nil {
			break
		}
		if funcKey(fn) == pkgHTTP+".StripPrefix" && len(c.Args) == 2 {
			if p, ok := d.str(c.Args[0], info); ok {
				strip = p
			}
			e = c.Args[1]
			continue
		}
		if d.prog.Decls[fn.Origin()] == nil {
			break
		}
		inner := -1
		for i, arg := range c.Args {
			if schema.Implements(info.TypeOf(arg), "ServeHTTP") {
				inner = i
			}
		}
		if inner < 0 {
			break
		}
		mw = append(mw, mwRef{c, info})
		e = c.Args[inner]
	}

	return e, mw, strip
}

// wrap records the application's own middleware applied to a whole router,
// as in http.ListenAndServe(addr, logging(mux)).
func (d *discovery) wrap(s site, fn *types.Func) {
	if d.prog.Decls[fn.Origin()] == nil {
		return
	}
	results := fn.Signature().Results()
	if results.Len() != 1 || !schema.Implements(results.At(0).Type(), "ServeHTTP") {
		return
	}
	for _, arg := range s.call.Args {
		if !schema.Implements(s.info.TypeOf(arg), "ServeHTTP") {
			continue
		}
		for _, o := range d.origins(arg, s.info, 0, visit{}) {
			if len(o.steps) == 0 {
				key := rootKey(o.root)
				d.wraps[key] = append(d.wraps[key], mwRef{s.call, s.info})
			}
		}
	}
}

func (d *discovery) chains(o origin, seen map[string]bool) []chain {
	rk := rootKey(o.root)
	var base []chain
	if ms := d.mounts[rk]; len(ms) > 0 {
		if seen[rk] {
			return nil
		}
		seen[rk] = true
		for _, m := range ms {
			parents := []origin{{}}
			if m.parent != nil {
				parents = d.origins(m.parent, m.info, 0, visit{})
			}
			for _, p := range parents {
				for _, c := range d.chains(p, seen) {
					base = append(base, chain{prefix: join(c.prefix, m.prefix), mw: concat(c.mw, m.mw)})
				}
			}
		}
		delete(seen, rk)
	} else {
		base = []chain{{}}
	}
	for i := range base {
		base[i].mw = concat(base[i].mw, d.wraps[rk], d.uses[o.key(0)])
	}
	for i, st := range o.steps {
		prefix := ""
		var mw []ast.Expr
		args := st.call.Args
		switch st.op.kind {
		case kindGroup:
			if len(args) > 0 {
				prefix, _ = d.str(args[0], st.info)
				mw = args[1:]
			}
		case kindWith:
			mw = args
		case kindCallback:
			if st.op.path >= 0 && st.op.path < len(args) {
				prefix, _ = d.str(args[st.op.path], st.info)
			}
		}
		for j := range base {
			base[j].prefix = join(base[j].prefix, prefix)
			base[j].mw = concat(base[j].mw, refs(mw, st.info), d.uses[o.key(i+1)])
		}
	}

	return base
}

func concat(lists ...[]mwRef) []mwRef {
	var out []mwRef
	for _, l := range lists {
		out = append(out, l...)
	}

	return out
}

func join(prefix, path string) string {
	if path == "" {
		return prefix
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}

	return strings.TrimSuffix(prefix, "/") + path
}

// splitPattern splits a net/http pattern such as "GET example.com/users/{id}"
// into its method and path.
func splitPattern(pattern string) (method, path string) {
	method, rest, ok := strings.Cut(pattern, " ")
	if !ok {
		method, rest = "", pattern
	}
	rest = strings.TrimSpace(rest)
	if i := strings.Index(rest, "/"); i > 0 {
		rest = rest[i:]
	}

	return method, rest
}

func (d *discovery) pos(n ast.Node) string {
	p := d.prog.Fset.Position(n.Pos())

	return p.Filename + ":" + strconv.Itoa(p.Line)
}

func (d *discovery) register(s site) []route {
	fn := callee(s.info, s.call)
	if fn == nil {
		return nil
	}
	fw, o, ok := lookup(fn)
	if !ok {
		return nil
	}
	switch o.kind {
	case kindRoute, kindMethodArg, kindMethodsArg, kindPattern, kindAny:
	default:
		return nil
	}
	args := s.call.Args
	if o.path >= len(args) {
		return nil
	}
	pattern, ok := d.str(args[o.path], s.info)
	if !ok {
		d.warn("%s: skipping a route whose path isn't a constant", d.pos(s.call))
		return nil
	}

	var methods []string
	switch o.kind {
	case kindRoute:
		methods = []string{o.method}
	case kindMethodArg:
		m, ok := d.str(args[0], s.info)
		if !ok {
			d.warn("%s: skipping a route whose method isn't a constant", d.pos(s.call))
			return nil
		}
		methods = []string{strings.ToUpper(m)}
	case kindMethodsArg:
		lit, ok := ast.Unparen(args[0]).(*ast.CompositeLit)
		if !ok {
			d.warn("%s: skipping a route whose methods aren't a list of constants", d.pos(s.call))
			return nil
		}
		for _, el := range lit.Elts {
			if m, ok := d.str(el, s.info); ok {
				methods = append(methods, strings.ToUpper(m))
			}
		}
	case kindPattern:
		method, path := splitPattern(pattern)
		if method == "" {
			if child, _, _ := d.unwrapRouter(args[o.path+1], s.info); len(d.origins(child, s.info, 0, visit{})) > 0 {
				return nil
			}
			d.warn("%s: skipping %s: it answers every method", d.pos(s.call), pattern)
			return nil
		}
		methods, pattern = []string{method}, path
	case kindAny:
		d.warn("%s: skipping %s: it answers every method", d.pos(s.call), pattern)
		return nil
	}

	handlers := args[o.path+1:]
	if len(handlers) == 0 {
		return nil
	}
	var handler ast.Expr
	var mw []ast.Expr
	switch fw.layout {
	case lastHandler:
		handler, mw = handlers[len(handlers)-1], handlers[:len(handlers)-1]
	case handlerFirst:
		handler, mw = handlers[0], handlers[1:]
	case oneHandler:
		handler = handlers[0]
	}

	var origins []origin
	if recvName(fn) == "" {
		origins = []origin{{}}
	} else {
		origins = d.origins(d.receiver(s), s.info, 0, visit{})
	}
	if len(origins) == 0 {
		d.warn("%s: skipping %s: can't trace the router it's registered on back to where it's made", d.pos(s.call), pattern)
		return nil
	}

	var out []route
	for _, org := range origins {
		for _, c := range d.chains(org, map[string]bool{}) {
			for _, m := range methods {
				out = append(out, route{
					fw:      fw,
					method:  m,
					raw:     join(c.prefix, pattern),
					handler: handler,
					info:    s.info,
					mw:      concat(c.mw, refs(mw, s.info)),
					pos:     d.pos(s.call),
				})
			}
		}
	}

	return out
}

// A handler is the function that answers a route.
type handler struct {
	name string
	doc  *ast.CommentGroup
	body *ast.BlockStmt
	info *types.Info
	pkg  *types.Package
	mw   []mwRef
}

func (d *discovery) handlers(e ast.Expr, info *types.Info, depth int) []handler {
	if depth > 6 {
		return nil
	}
	e = ast.Unparen(e)
	switch e := e.(type) {
	case *ast.FuncLit:
		return []handler{{body: e.Body, info: info}}
	case *ast.CallExpr:
		if tv, ok := info.Types[e.Fun]; ok && tv.IsType() && len(e.Args) == 1 {
			return d.handlers(e.Args[0], info, depth+1)
		}
		fn := callee(info, e)
		if fn == nil {
			return nil
		}
		decl := d.prog.Decls[fn.Origin()]
		for _, arg := range e.Args {
			if !isHandlerType(info.TypeOf(arg)) {
				continue
			}
			hs := d.handlers(arg, info, depth+1)
			if decl != nil {
				for i := range hs {
					hs[i].mw = append([]mwRef{{e, info}}, hs[i].mw...)
				}
			}
			return hs
		}
		if decl == nil || decl.Body == nil {
			return nil
		}
		var out []handler
		for _, r := range returns(decl.Body) {
			if len(r.Results) == 0 {
				continue
			}
			for _, h := range d.handlers(r.Results[0], d.prog.Info(decl), depth+1) {
				if h.name == "" {
					h.name, h.doc, h.pkg = fn.Name(), decl.Doc, fn.Pkg()
				}
				out = append(out, h)
			}
		}
		return out
	case *ast.Ident, *ast.SelectorExpr:
		switch obj := objectOf(e, info).(type) {
		case *types.Func:
			decl := d.prog.Decls[obj.Origin()]
			if decl == nil || decl.Body == nil {
				return nil
			}
			return []handler{{name: obj.Name(), doc: decl.Doc, body: decl.Body, info: d.prog.Info(decl), pkg: obj.Pkg()}}
		case *types.Var:
			var out []handler
			for _, r := range d.assigns[obj] {
				out = append(out, d.handlers(r.expr, r.info, depth+1)...)
			}
			if len(out) > 0 {
				return out
			}
		}
	}

	return d.serveHTTP(info.TypeOf(e))
}

func (d *discovery) serveHTTP(t types.Type) []handler {
	if t == nil {
		return nil
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil
	}
	if _, isFunc := n.Underlying().(*types.Signature); isFunc {
		return nil
	}
	fn, decl := d.prog.Method(n, "ServeHTTP")
	if decl == nil || decl.Body == nil {
		return nil
	}

	return []handler{{doc: decl.Doc, body: decl.Body, info: d.prog.Info(decl), pkg: fn.Pkg()}}
}

// isHandlerType reports whether t is a handler: a function that takes a
// framework's context or an http.ResponseWriter, or an http.Handler.
func isHandlerType(t types.Type) bool {
	if t == nil {
		return false
	}
	if sig, ok := types.Unalias(t).Underlying().(*types.Signature); ok {
		params := sig.Params()
		return params.Len() > 0 && contextTypes[schema.QualifiedName(params.At(0).Type())]
	}

	return schema.Implements(t, "ServeHTTP")
}

// middlewareName names a middleware by the function it calls or refers to,
// and returns the string constants passed to it.
func (d *discovery) middlewareName(m mwRef) (string, []string) {
	e, info := ast.Unparen(m.expr), m.info
	for range 4 {
		switch x := e.(type) {
		case *ast.CallExpr:
			fn := callee(info, x)
			if fn == nil {
				if tv, ok := info.Types[x.Fun]; ok && tv.IsType() && len(x.Args) == 1 {
					e = ast.Unparen(x.Args[0])
					continue
				}
				return "", nil
			}
			var scopes []string
			for _, arg := range x.Args {
				if s, ok := d.str(arg, info); ok {
					scopes = append(scopes, s)
				}
			}
			return funcKey(fn), scopes
		case *ast.Ident, *ast.SelectorExpr:
			switch obj := objectOf(x, info).(type) {
			case *types.Func:
				return funcKey(obj), nil
			case *types.Var:
				if rs := d.assigns[obj]; len(rs) == 1 {
					e, info = ast.Unparen(rs[0].expr), rs[0].info
					continue
				}
			}
			return "", nil
		default:
			return "", nil
		}
	}

	return "", nil
}

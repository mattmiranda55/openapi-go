package router

import (
	"go/types"
	"net/http"
	"strings"
)

const (
	pkgGin    = "github.com/gin-gonic/gin"
	pkgEcho4  = "github.com/labstack/echo/v4"
	pkgEcho5  = "github.com/labstack/echo/v5"
	pkgFiber2 = "github.com/gofiber/fiber/v2"
	pkgFiber3 = "github.com/gofiber/fiber/v3"
	pkgChi    = "github.com/go-chi/chi/v5"
	pkgRender = "github.com/go-chi/render"
	pkgHTTP   = "net/http"
)

type kind int

const (
	kindRoute kind = iota
	kindMethodArg
	kindMethodsArg
	kindPattern
	kindAny
	kindGroup
	kindWith
	kindCallback
	kindUse
	kindMount
)

// layout says where a route's handler sits among its arguments.
type layout int

const (
	// lastHandler: middleware first, then the handler (gin, fiber).
	lastHandler layout = iota
	// handlerFirst: the handler, then middleware (echo).
	handlerFirst
	// oneHandler: the handler alone (chi, net/http).
	oneHandler
)

// errorStyle is how a framework writes the errors it raises itself.
type errorStyle int

const (
	errorsEmpty errorStyle = iota
	errorsMessage
	errorsText
)

type op struct {
	kind   kind
	method string
	path   int
}

type framework struct {
	name     string
	pkg      string
	recvs    map[string]bool
	ops      map[string]op
	ctors    map[string]bool
	layout   layout
	errors   errorStyle
	validate string
}

func set(names ...string) map[string]bool {
	m := map[string]bool{}
	for _, n := range names {
		m[n] = true
	}

	return m
}

func verbs(names ...string) map[string]op {
	ops := map[string]op{}
	for _, n := range names {
		ops[n] = op{kind: kindRoute, method: strings.ToUpper(n), path: 0}
	}

	return ops
}

func with(ops map[string]op, more map[string]op) map[string]op {
	for k, v := range more {
		ops[k] = v
	}

	return ops
}

var frameworks = []*framework{
	{
		name:  "gin",
		pkg:   pkgGin,
		recvs: set("RouterGroup", "IRoutes", "IRouter", "Engine"),
		ops: with(verbs("GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"), map[string]op{
			"Any":    {kind: kindAny, path: 0},
			"Handle": {kind: kindMethodArg, path: 1},
			"Match":  {kind: kindMethodsArg, path: 1},
			"Group":  {kind: kindGroup, path: 0},
			"Use":    {kind: kindUse, path: -1},
		}),
		ctors:    set("New", "Default"),
		layout:   lastHandler,
		errors:   errorsEmpty,
		validate: "binding",
	},
	echo(pkgEcho4),
	echo(pkgEcho5),
	fiber(pkgFiber2),
	fiber(pkgFiber3),
	{
		name:  "chi",
		pkg:   pkgChi,
		recvs: set("Mux", "Router"),
		ops: with(verbs("Get", "Post", "Put", "Patch", "Delete", "Head", "Options", "Connect", "Trace"), map[string]op{
			"Method":     {kind: kindMethodArg, path: 1},
			"MethodFunc": {kind: kindMethodArg, path: 1},
			"Handle":     {kind: kindPattern, path: 0},
			"HandleFunc": {kind: kindPattern, path: 0},
			"Route":      {kind: kindCallback, path: 0},
			"Group":      {kind: kindCallback, path: -1},
			"With":       {kind: kindWith, path: -1},
			"Use":        {kind: kindUse, path: -1},
			"Mount":      {kind: kindMount, path: 0},
		}),
		ctors:    set("NewRouter", "NewMux"),
		layout:   oneHandler,
		errors:   errorsText,
		validate: "validate",
	},
	{
		name:  "net/http",
		pkg:   pkgHTTP,
		recvs: set("ServeMux"),
		ops: map[string]op{
			"Handle":     {kind: kindPattern, path: 0},
			"HandleFunc": {kind: kindPattern, path: 0},
		},
		ctors:    set("NewServeMux"),
		layout:   oneHandler,
		errors:   errorsText,
		validate: "validate",
	},
}

func echo(pkg string) *framework {
	return &framework{
		name:  "echo",
		pkg:   pkg,
		recvs: set("Echo", "Group"),
		ops: with(verbs("GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "CONNECT", "TRACE"), map[string]op{
			"Any":   {kind: kindAny, path: 0},
			"Match": {kind: kindMethodsArg, path: 1},
			"Add":   {kind: kindMethodArg, path: 1},
			"Group": {kind: kindGroup, path: 0},
			"Use":   {kind: kindUse, path: -1},
			"Pre":   {kind: kindUse, path: -1},
		}),
		ctors:    set("New"),
		layout:   handlerFirst,
		errors:   errorsMessage,
		validate: "validate",
	}
}

func fiber(pkg string) *framework {
	add := op{kind: kindMethodArg, path: 1}
	if pkg == pkgFiber3 {
		add = op{kind: kindMethodsArg, path: 1}
	}

	return &framework{
		name:  "fiber",
		pkg:   pkg,
		recvs: set("App", "Group", "Router"),
		ops: with(verbs("Get", "Head", "Post", "Put", "Delete", "Connect", "Options", "Trace", "Patch"), map[string]op{
			"All":   {kind: kindAny, path: 0},
			"Add":   add,
			"Group": {kind: kindGroup, path: 0},
			"Route": {kind: kindCallback, path: 0},
			"Use":   {kind: kindUse, path: -1},
			"Mount": {kind: kindMount, path: 0},
		}),
		ctors:    set("New"),
		layout:   lastHandler,
		errors:   errorsText,
		validate: "validate",
	}
}

var byPkg = func() map[string]*framework {
	m := map[string]*framework{}
	for _, fw := range frameworks {
		m[fw.pkg] = fw
	}

	return m
}()

// lookup finds the routing operation a call makes, such as gin's
// RouterGroup.GET or chi's Router.Route.
func lookup(fn *types.Func) (*framework, op, bool) {
	if fn.Pkg() == nil {
		return nil, op{}, false
	}
	fw := byPkg[fn.Pkg().Path()]
	if fw == nil {
		return nil, op{}, false
	}
	recv := recvName(fn)
	if recv == "" {
		if fw.pkg == pkgHTTP && (fn.Name() == "Handle" || fn.Name() == "HandleFunc") {
			return fw, fw.ops[fn.Name()], true
		}
		return nil, op{}, false
	}
	if !fw.recvs[recv] {
		return nil, op{}, false
	}
	o, ok := fw.ops[fn.Name()]

	return fw, o, ok
}

func isCtor(fn *types.Func) (*framework, bool) {
	if fn.Pkg() == nil || recvName(fn) != "" {
		return nil, false
	}
	fw := byPkg[fn.Pkg().Path()]
	if fw == nil || !fw.ctors[fn.Name()] {
		return nil, false
	}

	return fw, true
}

func recvName(fn *types.Func) string {
	recv := fn.Signature().Recv()
	if recv == nil {
		return ""
	}
	t := recv.Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj().Name()
	}

	return ""
}

// funcKey names a function or method by package path, receiver type and
// name, as in "github.com/gin-gonic/gin.Context.JSON".
func funcKey(fn *types.Func) string {
	fn = fn.Origin()
	pkg := ""
	if fn.Pkg() != nil {
		pkg = fn.Pkg().Path() + "."
	}
	if recv := recvName(fn); recv != "" {
		if recv == "DefaultCtx" {
			recv = "Ctx"
		}
		return pkg + recv + "." + fn.Name()
	}

	return pkg + fn.Name()
}

// contextTypes are the types a handler or helper reads the request through.
var contextTypes = set(
	pkgGin+".Context",
	pkgEcho4+".Context",
	pkgEcho5+".Context",
	pkgFiber2+".Ctx",
	pkgFiber3+".Ctx",
	pkgFiber3+".DefaultCtx",
	pkgHTTP+".ResponseWriter",
	pkgHTTP+".Request",
)

// statusByName maps an error variable's name, such as echo.ErrNotFound or
// fiber.ErrTooManyRequests, to its status.
var statusByName = func() map[string]int {
	m := map[string]int{
		"StatusRequestEntityTooLarge": http.StatusRequestEntityTooLarge,
		"ProxyAuthRequired":           http.StatusProxyAuthRequired,
		"Teapot":                      http.StatusTeapot,
	}
	for code := 400; code < 600; code++ {
		text := http.StatusText(code)
		if text == "" {
			continue
		}
		name := strings.NewReplacer(" ", "", "-", "", "'", "").Replace(text)
		m[name] = code
	}

	return m
}()

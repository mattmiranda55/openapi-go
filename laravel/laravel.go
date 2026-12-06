// Package laravel builds an OpenAPI document for an application written with
// Laravel for Go (go.laravel.com). It takes the application's route list,
// loads the application's packages, and reads each route's handler to infer
// its parameters, request body and responses.
package laravel

import (
	"context"
	"fmt"
	"go/types"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"github.com/mattmiranda55/openapi-go/internal/source"
	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/schema"
)

type Config struct {
	// Dir is the application's module root. Packages load from here.
	Dir string
	// Patterns are the package patterns to load, "./..." when empty.
	Patterns []string
	// Routes is the application's route list, from App.Routes or
	// routing.Router.Routes.
	Routes []web.Route
	// Include keeps only routes whose URI matches one of these patterns,
	// where "*" matches any text. Every route is kept when it's empty.
	Include []string
	// Exclude drops routes whose URI matches one of these patterns.
	Exclude []string

	Info            openapi.Info
	Servers         []openapi.Server
	SecuritySchemes map[string]*openapi.SecurityScheme

	// Middleware describes what each middleware adds to an operation, keyed
	// by its name in web.Route.Middleware. A key may use "*" to match any
	// text, as in "go.laravel.com/auth.via[*]".
	Middleware map[string]Middleware
	// Responses lists the application's own response helpers.
	Responses []ResponseHelper

	// Warn receives problems that don't stop generation, such as a route
	// whose handler can't be found in the loaded packages.
	Warn func(message string)
}

type Middleware struct {
	// Responses are the error statuses the middleware may answer with, such
	// as 401 for authentication or 429 for a rate limit.
	Responses []int `json:"responses"`
	// Security names a scheme in SecuritySchemes that the middleware
	// enforces.
	Security string `json:"security"`
	// Scopes reads the middleware's string arguments in the route file as
	// the scopes its security requirement lists. The route list only holds
	// the middleware's type name, so the arguments come from the source.
	Scopes bool `json:"scopes"`
}

type ResponseHelper struct {
	// Func is the helper's qualified name, such as "app/support/api.Item".
	Func string `json:"func"`
	// Status is the status the helper responds with.
	Status int `json:"status"`
	// Wrap names the property the helper nests its first argument under,
	// such as "data". When empty, the argument is the whole body.
	Wrap string `json:"wrap"`
}

// Generate builds the document. It fails when the packages don't load or a
// route's handler can't be read, rather than writing a partial document.
func Generate(ctx context.Context, cfg Config) (*openapi.Document, error) {
	prog, err := source.Load(ctx, cfg.Dir, cfg.Patterns)
	if err != nil {
		return nil, err
	}

	g := &generator{
		cfg:       cfg,
		prog:      prog,
		schemas:   schema.New(),
		responses: map[string]*openapi.Response{},
		jsonNames: map[*types.Var]string{},
	}
	g.schemas.Doc = prog.Doc
	g.schemas.Hooks = append(g.schemas.Hooks, laravelTypes)
	g.registrations = scanRoutes(prog)

	doc := &openapi.Document{
		OpenAPI: openapi.Version,
		Info:    cfg.Info,
		Servers: cfg.Servers,
		Paths:   map[string]*openapi.PathItem{},
	}

	tags := map[string]bool{}
	opIDs := map[string]int{}
	for _, route := range cfg.Routes {
		if !g.included(route) {
			continue
		}
		methods := operationMethods(route.Methods)
		if len(methods) == 0 {
			// Fallback routes answer every method and have no name.
			if route.Name != "" {
				g.warn("skipping %s: it answers every method", route.URI)
			}
			continue
		}
		path, params := pathOf(route.URI)
		item := doc.Paths[path]
		if item == nil {
			item = &openapi.PathItem{}
			doc.Paths[path] = item
		}
		for _, method := range methods {
			op, err := g.operation(route, method, params)
			if err != nil {
				return nil, fmt.Errorf("%s %s: %w", method, route.URI, err)
			}
			opIDs[op.OperationID]++
			if n := opIDs[op.OperationID]; n > 1 {
				op.OperationID += "." + strings.ToLower(method)
			}
			if method == http.MethodPatch && slices.Contains(route.Methods, http.MethodPut) {
				op.Description = strings.TrimSpace(op.Description + "\n\nPUT works the same way.")
			}
			for _, tag := range op.Tags {
				tags[tag] = true
			}
			item.Set(method, op)
		}
	}

	for _, name := range slices.Sorted(mapsKeys(tags)) {
		doc.Tags = append(doc.Tags, openapi.Tag{Name: name})
	}

	components := &openapi.Components{
		Schemas:         g.schemas.Components,
		SecuritySchemes: cfg.SecuritySchemes,
	}
	if len(g.responses) > 0 {
		components.Responses = g.responses
	}
	if len(components.Schemas) == 0 {
		components.Schemas = nil
	}
	if components.Schemas != nil || components.Responses != nil || components.SecuritySchemes != nil {
		doc.Components = components
	}

	return doc, nil
}

type generator struct {
	cfg           Config
	prog          *source.Program
	schemas       *schema.Generator
	responses     map[string]*openapi.Response
	registrations []registration
	jsonNames     map[*types.Var]string
}

func (g *generator) warn(format string, args ...any) {
	if g.cfg.Warn != nil {
		g.cfg.Warn(fmt.Sprintf(format, args...))
	}
}

func (g *generator) included(route web.Route) bool {
	if route.Standard || route.Handler == "" {
		return false
	}
	if len(g.cfg.Include) > 0 && !slices.ContainsFunc(g.cfg.Include, func(p string) bool { return match(p, route.URI) }) {
		return false
	}

	return !slices.ContainsFunc(g.cfg.Exclude, func(p string) bool { return match(p, route.URI) })
}

// operationMethods drops the HEAD that every GET route also answers, and the
// PUT of a resource's update route, which also answers PATCH.
func operationMethods(methods []string) []string {
	var out []string
	for _, m := range methods {
		if m == http.MethodHead && slices.Contains(methods, http.MethodGet) {
			continue
		}
		if m == http.MethodPut && slices.Contains(methods, http.MethodPatch) {
			continue
		}
		out = append(out, m)
	}

	return out
}

// A pathParam is one {name} segment of a route's URI.
type pathParam struct {
	Name     string
	Column   string
	Wildcard bool
	Optional bool
}

// pathOf turns a route URI into an OpenAPI path: "{post:slug}" becomes
// "{post}", "{path...}" becomes "{path}" and "{year?}" becomes "{year}".
func pathOf(uri string) (string, []pathParam) {
	var params []pathParam
	segments := strings.Split(uri, "/")
	for i, seg := range segments {
		if !strings.HasPrefix(seg, "{") || !strings.HasSuffix(seg, "}") {
			continue
		}
		inner := seg[1 : len(seg)-1]
		p := pathParam{}
		if strings.HasSuffix(inner, "...") {
			p.Wildcard = true
			inner = strings.TrimSuffix(inner, "...")
		}
		if strings.HasSuffix(inner, "?") {
			p.Optional = true
			inner = strings.TrimSuffix(inner, "?")
		}
		p.Name, p.Column, _ = strings.Cut(inner, ":")
		params = append(params, p)
		segments[i] = "{" + p.Name + "}"
	}

	return strings.Join(segments, "/"), params
}

// match reports whether text matches pattern, where "*" matches any run of
// characters, slashes included.
func match(pattern, text string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == text
	}
	if !strings.HasPrefix(text, parts[0]) {
		return false
	}
	text = text[len(parts[0]):]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(text, part)
		if i < 0 {
			return false
		}
		text = text[i+len(part):]
	}

	return strings.HasSuffix(text, parts[len(parts)-1])
}

func mapsKeys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func statusKey(status int) string {
	return strconv.Itoa(status)
}

// Package router builds an OpenAPI document for an application that routes
// with gin, echo, fiber, chi or net/http. It reads the application's source
// for route registrations, follows each router back to where it's made to
// learn its prefix and middleware, and reads each handler to infer its
// parameters, request body and responses.
package router

import (
	"context"
	"fmt"
	"go/ast"
	"go/types"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/mattmiranda55/openapi-go/adapter"
	"github.com/mattmiranda55/openapi-go/internal/naming"
	"github.com/mattmiranda55/openapi-go/internal/source"
	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/schema"
)

type Config struct {
	// Dir is the application's module root. Packages load from here.
	Dir string
	// Patterns are the package patterns to load, "./..." when empty.
	Patterns []string
	// Include keeps only routes whose path matches one of these patterns,
	// where "*" matches any text. Every route is kept when it's empty.
	Include []string
	// Exclude drops routes whose path matches one of these patterns.
	Exclude []string
	// SkipPackages leaves out routes whose handler is declared in one of
	// these packages, such as the generated package that serves the docs.
	SkipPackages []string

	Info            openapi.Info
	Servers         []openapi.Server
	SecuritySchemes map[string]*openapi.SecurityScheme

	// Middleware describes what each middleware adds to an operation, keyed
	// by the qualified name of the function it calls or refers to.
	Middleware map[string]adapter.Middleware
	// ValidateTag is the struct tag that holds validation rules. It's
	// "binding" for gin and "validate" for the others when empty.
	ValidateTag string

	// Warn receives problems that don't stop generation, such as a route
	// whose path isn't a constant.
	Warn func(message string)
}

// Generate builds the document. It fails when the packages don't load.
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
		touched:   map[*ast.FuncDecl]bool{},
		defsCache: map[*ast.FuncDecl]map[*types.Var]ast.Expr{},
	}
	g.schemas.Doc = prog.Doc
	g.schemas.Hooks = append(g.schemas.Hooks, func(_ *schema.Generator, t types.Type) (*openapi.Schema, bool) {
		if isFileHeader(t) {
			return binary(), true
		}
		return nil, false
	})

	disc, routes := discover(prog, g.warn)
	g.disc = disc

	var entries []entry
	seen := map[string]bool{}
	for _, rt := range routes {
		path, params := convertPath(rt.fw, rt.raw)
		if !g.included(path) || seen[rt.method+" "+path] {
			continue
		}
		seen[rt.method+" "+path] = true
		entries = append(entries, entry{rt: rt, path: path, params: params})
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].path != entries[j].path {
			return entries[i].path < entries[j].path
		}
		return methodOrder(entries[i].rt.method) < methodOrder(entries[j].rt.method)
	})
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.path
	}
	g.prefix = commonPrefix(paths)

	doc := &openapi.Document{
		OpenAPI: openapi.Version,
		Info:    cfg.Info,
		Servers: cfg.Servers,
		Paths:   map[string]*openapi.PathItem{},
	}
	tags := map[string]bool{}
	opIDs := map[string]int{}
	for _, e := range entries {
		hs := disc.handlers(e.rt.handler, e.rt.info, 0)
		if len(hs) == 0 {
			g.warn("%s: skipping %s %s: can't find its handler in the loaded packages", e.rt.pos, e.rt.method, e.path)
			continue
		}
		if hs[0].pkg != nil && slices.Contains(cfg.SkipPackages, hs[0].pkg.Path()) {
			continue
		}
		op := g.operation(e, hs[0])
		opIDs[op.OperationID]++
		if n := opIDs[op.OperationID]; n > 1 {
			op.OperationID += "." + strings.ToLower(e.rt.method)
		}
		item := doc.Paths[e.path]
		if item == nil {
			item = &openapi.PathItem{}
		}
		if !item.Set(e.rt.method, op) {
			g.warn("%s: skipping %s %s: OpenAPI 3.1 has no %s operations", e.rt.pos, e.rt.method, e.path, e.rt.method)
			continue
		}
		doc.Paths[e.path] = item
		for _, tag := range op.Tags {
			tags[tag] = true
		}
	}

	for _, name := range slices.Sorted(keys(tags)) {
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
	cfg       Config
	prog      *source.Program
	disc      *discovery
	schemas   *schema.Generator
	responses map[string]*openapi.Response
	touched   map[*ast.FuncDecl]bool
	defsCache map[*ast.FuncDecl]map[*types.Var]ast.Expr
	prefix    int
}

type entry struct {
	rt     route
	path   string
	params []pathParam
}

func (g *generator) warn(format string, args ...any) {
	if g.cfg.Warn != nil {
		g.cfg.Warn(fmt.Sprintf(format, args...))
	}
}

func (g *generator) included(path string) bool {
	if len(g.cfg.Include) > 0 && !slices.ContainsFunc(g.cfg.Include, func(p string) bool { return adapter.Match(p, path) }) {
		return false
	}

	return !slices.ContainsFunc(g.cfg.Exclude, func(p string) bool { return adapter.Match(p, path) })
}

func methodOrder(m string) int {
	order := []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}
	if i := slices.Index(order, m); i >= 0 {
		return i
	}

	return len(order)
}

func keys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

// A pathParam is one parameter of a route's path, with the schema its
// pattern gives it, if any.
type pathParam struct {
	name   string
	schema *openapi.Schema
}

var (
	colonParam = regexp.MustCompile(`([:*+])([A-Za-z0-9_]*)(<[^>]*>)?\??`)
	braceParam = regexp.MustCompile(`\{([^}:]+)(?::([^}]*))?\}`)
	digits     = regexp.MustCompile(`^(\[0-9\]|\\d)[+*]$|^(\[0-9\]|\\d)\{\d+(,\d*)?\}$`)
	version    = regexp.MustCompile(`^v\d+$`)
)

var constraints = map[string]*openapi.Schema{
	"int":   {Type: openapi.Types{"integer"}, Format: "int64"},
	"bool":  {Type: openapi.Types{"boolean"}},
	"float": {Type: openapi.Types{"number"}},
	"guid":  {Type: openapi.Types{"string"}, Format: "uuid"},
	"alpha": {Type: openapi.Types{"string"}, Pattern: "^[a-zA-Z]+$"},
}

// convertPath turns a framework's route path into an OpenAPI path:
// ":id" and "*file" become "{id}" and "{file}", chi's "{id:[0-9]+}" becomes
// "{id}", and net/http's "{path...}" becomes "{path}".
func convertPath(fw *framework, raw string) (string, []pathParam) {
	var params []pathParam
	var path string
	switch fw.name {
	case "chi", "net/http":
		path = braceParam.ReplaceAllStringFunc(raw, func(m string) string {
			sub := braceParam.FindStringSubmatch(m)
			name, pattern := strings.TrimSuffix(sub[1], "..."), sub[2]
			if name == "$" {
				return ""
			}
			var s *openapi.Schema
			if pattern != "" {
				if digits.MatchString(pattern) {
					s = &openapi.Schema{Type: openapi.Types{"integer"}, Format: "int64"}
				} else {
					s = &openapi.Schema{Type: openapi.Types{"string"}, Pattern: "^" + pattern + "$"}
				}
			}
			params = append(params, pathParam{name: name, schema: s})
			return "{" + name + "}"
		})
		path = wildcards(path, &params)
	default:
		path = colonParam.ReplaceAllStringFunc(raw, func(m string) string {
			sub := colonParam.FindStringSubmatch(m)
			name := sub[2]
			if sub[1] != ":" && (name == "" || strings.Trim(name, "0123456789") == "") {
				name = "wildcard"
			}
			if name == "" {
				return m
			}
			var s *openapi.Schema
			if c := strings.Trim(sub[3], "<>"); c != "" {
				if base, ok := constraints[c]; ok {
					cp := *base
					s = &cp
				}
			}
			params = append(params, pathParam{name: name, schema: s})
			return "{" + name + "}"
		})
	}

	for strings.Contains(path, "//") {
		path = strings.ReplaceAll(path, "//", "/")
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	if path == "" {
		path = "/"
	}

	return path, params
}

func wildcards(path string, params *[]pathParam) string {
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if s == "*" {
			segs[i] = "{wildcard}"
			*params = append(*params, pathParam{name: "wildcard"})
		}
	}

	return strings.Join(segs, "/")
}

func segments(path string) []string {
	var out []string
	for _, s := range strings.Split(path, "/") {
		if s != "" {
			out = append(out, s)
		}
	}

	return out
}

func isStatic(seg string) bool {
	return !strings.HasPrefix(seg, "{")
}

// commonPrefix counts the leading path segments every route shares, such as
// "api" and "v1", leaving each route at least one static segment for a tag.
func commonPrefix(paths []string) int {
	var shared []string
	first := true
	for _, p := range paths {
		segs := segments(p)
		if len(segs) == 0 {
			continue
		}
		if first {
			shared, first = segs, false
			continue
		}
		n := 0
		for n < len(shared) && n < len(segs) && shared[n] == segs[n] {
			n++
		}
		shared = shared[:n]
	}
	n := len(shared)
	for _, p := range paths {
		segs := segments(p)
		last := -1
		for i, s := range segs {
			if isStatic(s) {
				last = i
			}
		}
		if last >= 0 && last < n {
			n = last
		}
	}

	return n
}

func (g *generator) tagOf(path string, h handler) string {
	segs := segments(path)
	for i := g.prefix; i < len(segs); i++ {
		if isStatic(segs[i]) && segs[i] != "api" && !version.MatchString(segs[i]) {
			return naming.Title(naming.Words(segs[i]))
		}
	}
	if h.pkg != nil {
		return naming.Title(naming.Words(h.pkg.Name()))
	}

	return "Default"
}

var crud = set("index", "list", "all", "show", "get", "find", "read", "view", "fetch",
	"store", "create", "new", "add", "update", "edit", "patch", "put", "replace",
	"destroy", "delete", "remove")

type names struct {
	id, summary, description, tag string
}

func (g *generator) names(e entry, h handler) names {
	n := names{tag: g.tagOf(e.path, h)}
	n.summary = derivedSummary(e, h)
	n.id = lowerCamel(n.summary)
	docName := h.name
	if docName == "" {
		docName = "ServeHTTP"
	}
	if doc := source.DocText(h.doc, docName); doc != "" {
		n.summary, n.description = splitDoc(doc)
	}

	return n
}

func derivedSummary(e entry, h handler) string {
	name := strings.TrimSuffix(h.name, "Handler")
	if name != "" && !crud[strings.ToLower(name)] {
		return naming.UpperFirst(naming.Words(naming.Snake(name)))
	}

	segs := segments(e.path)
	resource, parent := "", ""
	sawParam := false
	for i := len(segs) - 1; i >= 0; i-- {
		if !isStatic(segs[i]) {
			if resource != "" {
				sawParam = true
			}
			continue
		}
		if resource == "" {
			resource = segs[i]
			continue
		}
		if sawParam {
			parent = segs[i]
		}
		break
	}
	if resource == "" {
		return naming.UpperFirst(strings.ToLower(e.rt.method)) + " " + e.path
	}
	plural := naming.Words(resource)
	single := naming.Singular(plural)
	if parent != "" {
		p := naming.Singular(naming.Words(parent))
		plural, single = p+" "+plural, p+" "+single
	}
	item := len(segs) > 0 && !isStatic(segs[len(segs)-1])

	switch e.rt.method {
	case http.MethodGet:
		if item {
			return "Get " + single
		}
		return "List " + plural
	case http.MethodPost:
		return "Create " + single
	case http.MethodPut, http.MethodPatch:
		return "Update " + single
	case http.MethodDelete:
		return "Delete " + single
	}

	return naming.UpperFirst(strings.ToLower(e.rt.method)) + " " + plural
}

func lowerCamel(s string) string {
	var b strings.Builder
	for i, w := range strings.Fields(s) {
		w = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, w)
		if i == 0 {
			b.WriteString(strings.ToLower(w))
			continue
		}
		b.WriteString(naming.UpperFirst(w))
	}

	return b.String()
}

// splitDoc takes a doc comment's first sentence as the summary and the rest
// as the description.
func splitDoc(doc string) (summary, description string) {
	first, rest, _ := strings.Cut(doc, "\n\n")
	first = strings.Join(strings.Fields(first), " ")
	if i := strings.Index(first, ". "); i >= 0 {
		rest = strings.TrimSpace(first[i+2:] + "\n\n" + rest)
		first = first[:i+1]
	}

	return strings.TrimSuffix(first, "."), strings.TrimSpace(rest)
}

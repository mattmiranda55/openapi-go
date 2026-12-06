package laravel

import (
	"encoding/json"
	"fmt"
	"go/types"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"go.laravel.com/web"

	"github.com/mattmiranda55/openapi-go/adapter"
	"github.com/mattmiranda55/openapi-go/internal/naming"
	"github.com/mattmiranda55/openapi-go/internal/source"
	"github.com/mattmiranda55/openapi-go/openapi"
)

func (g *generator) operation(route web.Route, method string, params []pathParam) (*openapi.Operation, error) {
	fn, decl := g.prog.FuncByName(route.Handler)
	if decl == nil {
		return nil, fmt.Errorf("can't find the handler %s in the loaded packages; load its package or exclude the route", route.Handler)
	}

	path, _ := pathOf(route.URI)
	n := nameRoute(route.Name, route.Handler, path)
	op := &openapi.Operation{
		OperationID: n.ID,
		Summary:     n.Summary,
		Tags:        []string{n.Tag},
		Responses:   map[string]*openapi.Response{},
	}
	if doc := source.DocText(decl.Doc, fn.Name()); doc != "" {
		op.Summary, op.Description = splitDoc(doc)
	}

	a := g.analyze(decl)

	for _, p := range params {
		op.Parameters = append(op.Parameters, g.pathParameter(route, p, a))
	}
	queryRequired := false
	if a.query != nil {
		var query []*openapi.Parameter
		query, queryRequired = g.queryParameters(a.query, a.queryRules)
		op.Parameters = append(op.Parameters, query...)
	}
	if p := pageParameter(a); p != nil && !slices.ContainsFunc(op.Parameters, func(q *openapi.Parameter) bool {
		return q.In == "query" && q.Name == p.Name
	}) {
		op.Parameters = append(op.Parameters, p)
	}

	if a.body != nil && method != http.MethodGet && method != http.MethodHead {
		op.RequestBody = g.requestBody(a)
	}

	g.successResponses(op, a)

	errors := map[int]bool{}
	for status := range a.errors {
		errors[status] = true
	}
	if queryRequired {
		errors[http.StatusBadRequest] = true
	}

	security := openapi.SecurityRequirement{}
	var schemes []string
	for _, name := range route.Middleware {
		for _, key := range slices.Sorted(mapsKeys(g.cfg.Middleware)) {
			if !adapter.Match(key, name) {
				continue
			}
			m := g.cfg.Middleware[key]
			for _, status := range m.Responses {
				errors[status] = true
			}
			if m.Security == "" {
				continue
			}
			if _, ok := security[m.Security]; !ok {
				schemes = append(schemes, m.Security)
				security[m.Security] = []string{}
			}
			if m.Scopes {
				for _, scope := range scopesFor(g.registrations, route.Handler, key) {
					if !slices.Contains(security[m.Security], scope) {
						security[m.Security] = append(security[m.Security], scope)
					}
				}
			}
		}
	}
	if len(schemes) > 0 {
		op.Security = []openapi.SecurityRequirement{security}
	}

	for status := range errors {
		op.Responses[statusKey(status)] = g.errorResponse(status, queryRequired && status == http.StatusBadRequest)
	}

	return op, nil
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

func (g *generator) pathParameter(route web.Route, p pathParam, a *analysis) *openapi.Parameter {
	param := &openapi.Parameter{Name: p.Name, In: "path", Required: true, Schema: openapi.Type("string")}
	if m, ok := a.models[p.Name]; ok {
		column := p.Column
		if column == "" {
			column = route.Fields[p.Name]
		}
		if column == "" {
			column = "id"
		}
		if field := modelField(m, column); field != nil {
			param.Schema = g.schemas.Schema(field.Type()).NonNull()
		}
		label := column
		if label == "id" {
			label = "ID"
		} else {
			label = naming.Words(label)
		}
		param.Description = "The " + naming.Words(p.Name) + "'s " + label + "."
		return param
	}
	if a.ints[p.Name] {
		param.Schema = &openapi.Schema{Type: openapi.Types{"integer"}, Format: "int64"}
	}

	return param
}

// modelField finds the struct field of a model that stores column: a db tag
// naming it, or a field whose snake case name is the column.
func modelField(t types.Type, column string) *types.Var {
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	for i := range st.NumFields() {
		f := st.Field(i)
		dbName, _, _ := strings.Cut(reflect.StructTag(st.Tag(i)).Get("db"), ",")
		if dbName == column || (dbName == "" && naming.Snake(f.Name()) == column) {
			return f
		}
	}

	return nil
}

func (g *generator) queryParameters(t types.Type, inline []ruleSource) ([]*openapi.Parameter, bool) {
	obj := g.requestObject(t, inline)
	var params []*openapi.Parameter
	anyRequired := false
	for _, name := range obj.Properties.Keys() {
		s, _ := obj.Properties.Get(name)
		s = s.NonNull()
		desc := s.Description
		if s.Ref == "" {
			c := *s
			c.Description = ""
			s = &c
		}
		required := slices.Contains(obj.Required, name)
		anyRequired = anyRequired || required
		params = append(params, &openapi.Parameter{
			Name:        name,
			In:          "query",
			Description: desc,
			Required:    required,
			Schema:      s,
		})
	}

	return params, anyRequired
}

func pageParameter(a *analysis) *openapi.Parameter {
	if a.pageParam == "" || a.paginator == "" {
		return nil
	}
	if a.paginator == "cursor" {
		name := a.pageParam
		if name == "page" {
			name = "cursor"
		}
		return &openapi.Parameter{
			Name:        name,
			In:          "query",
			Description: "The cursor of the page to read, from next_cursor or prev_cursor.",
			Schema:      openapi.Type("string"),
		}
	}

	return &openapi.Parameter{
		Name:        a.pageParam,
		In:          "query",
		Description: "The page number, from 1.",
		Schema:      &openapi.Schema{Type: openapi.Types{"integer"}, Minimum: openapi.Float(1)},
	}
}

func (g *generator) requestBody(a *analysis) *openapi.RequestBody {
	var body *openapi.Schema
	if a.bodyRaw {
		body = g.schemas.Schema(a.body)
	} else {
		body = g.requestObject(a.body, a.bodyRules)
	}
	contentType := "application/json"
	if hasUpload(body) {
		contentType = "multipart/form-data"
	}

	return &openapi.RequestBody{
		Required: true,
		Content:  map[string]*openapi.MediaType{contentType: {Schema: body}},
	}
}

func hasUpload(s *openapi.Schema) bool {
	if s == nil {
		return false
	}
	if s.Format == "binary" {
		return true
	}
	for _, key := range s.Properties.Keys() {
		p, _ := s.Properties.Get(key)
		if hasUpload(p) || hasUpload(p.Items) || slices.ContainsFunc(p.AnyOf, hasUpload) {
			return true
		}
	}

	return false
}

func (g *generator) successResponses(op *openapi.Operation, a *analysis) {
	type entry struct {
		contentType string
		schemas     []*openapi.Schema
		seen        []string
	}
	byStatus := map[int]*entry{}
	var order []int
	for _, s := range a.successes {
		e := byStatus[s.Status]
		if e == nil {
			e = &entry{contentType: s.ContentType}
			byStatus[s.Status] = e
			order = append(order, s.Status)
		}
		if s.Schema == nil {
			continue
		}
		key, _ := json.Marshal(s.Schema)
		if !slices.Contains(e.seen, string(key)) {
			e.seen = append(e.seen, string(key))
			e.schemas = append(e.schemas, s.Schema)
		}
	}

	if len(order) == 0 {
		op.Responses["200"] = &openapi.Response{Description: http.StatusText(http.StatusOK)}
		return
	}
	for _, status := range order {
		e := byStatus[status]
		res := &openapi.Response{Description: http.StatusText(status)}
		if e.contentType != "" && len(e.schemas) > 0 {
			body := e.schemas[0]
			if len(e.schemas) > 1 {
				body = &openapi.Schema{OneOf: e.schemas}
			}
			res.Content = map[string]*openapi.MediaType{e.contentType: {Schema: body}}
		}
		op.Responses[statusKey(status)] = res
	}
}

var errorNames = map[int]string{
	http.StatusBadRequest:          "BadRequest",
	http.StatusUnauthorized:        "Unauthenticated",
	http.StatusForbidden:           "Forbidden",
	http.StatusNotFound:            "NotFound",
	http.StatusConflict:            "Conflict",
	http.StatusUnprocessableEntity: "ValidationFailed",
	http.StatusTooManyRequests:     "TooManyRequests",
}

var errorDescriptions = map[int]string{
	http.StatusUnauthorized:        "The request has no valid bearer token.",
	http.StatusForbidden:           "The request isn't allowed to do this.",
	http.StatusNotFound:            "A record in the path doesn't exist.",
	http.StatusUnprocessableEntity: "The input failed validation.",
	http.StatusTooManyRequests:     "Too many requests. Wait for the time in the Retry-After header.",
}

// errorResponse returns a reference to a shared response for an error
// status. Laravel for Go answers API routes with {"message": ...}, and with
// an errors object for invalid input.
func (g *generator) errorResponse(status int, invalidQuery bool) *openapi.Response {
	name := errorNames[status]
	if name == "" {
		name = strings.ReplaceAll(http.StatusText(status), " ", "")
		name = strings.ReplaceAll(name, "-", "")
	}
	validation := status == http.StatusUnprocessableEntity
	if invalidQuery {
		name, validation = "InvalidQuery", true
	}

	if _, ok := g.responses[name]; !ok {
		description := errorDescriptions[status]
		if invalidQuery {
			description = "The query string failed validation."
		}
		if description == "" {
			description = http.StatusText(status)
		}
		body := g.errorSchema()
		if validation {
			body = g.validationSchema()
		}
		g.responses[name] = &openapi.Response{
			Description: description,
			Content:     map[string]*openapi.MediaType{"application/json": {Schema: body}},
		}
		if status == http.StatusTooManyRequests {
			g.responses[name].Headers = map[string]*openapi.Header{
				"Retry-After": {Description: "Seconds to wait before the next request.", Schema: openapi.Type("integer")},
			}
		}
	}

	return &openapi.Response{Ref: "#/components/responses/" + name}
}

func (g *generator) errorSchema() *openapi.Schema {
	if _, ok := g.schemas.Components["Error"]; !ok {
		g.schemas.Components["Error"] = openapi.Object("message", openapi.Type("string")).WithRequired()
	}

	return openapi.Ref("Error")
}

func (g *generator) validationSchema() *openapi.Schema {
	if _, ok := g.schemas.Components["ValidationError"]; !ok {
		errors := openapi.Type("object")
		errors.AdditionalProperties = &openapi.Schema{Type: openapi.Types{"array"}, Items: openapi.Type("string")}
		errors.Description = "The messages for each invalid field, keyed by its path, such as address.city or tags.0."
		g.schemas.Components["ValidationError"] = openapi.Object(
			"message", openapi.Type("string"),
			"errors", errors,
		).WithRequired()
	}

	return openapi.Ref("ValidationError")
}

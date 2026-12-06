package router

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/mattmiranda55/openapi-go/adapter"
	"github.com/mattmiranda55/openapi-go/openapi"
)

// ignoredHeaders are headers OpenAPI describes elsewhere, so it ignores
// header parameters with these names.
var ignoredHeaders = []string{"accept", "content-type", "authorization"}

func (g *generator) operation(e entry, h handler) *openapi.Operation {
	a := g.analyze(h, e.rt.method)
	n := g.names(e, h)
	op := &openapi.Operation{
		OperationID: n.id,
		Summary:     n.summary,
		Description: n.description,
		Tags:        []string{n.tag},
		Responses:   map[string]*openapi.Response{},
	}
	validate := g.cfg.ValidateTag
	if validate == "" {
		validate = e.rt.fw.validate
	}

	g.parameters(op, e, a, validate)
	if e.rt.method != http.MethodGet && e.rt.method != http.MethodHead {
		op.RequestBody = g.requestBody(a, validate)
	}
	g.responsesOf(op, e, h, a)

	return op
}

func (g *generator) parameters(op *openapi.Operation, e entry, a *analysis, validate string) {
	seen := map[string]bool{}
	add := func(p *openapi.Parameter) {
		key := p.In + ":" + strings.ToLower(p.Name)
		if seen[key] {
			return
		}
		if p.In == "header" && slices.Contains(ignoredHeaders, strings.ToLower(p.Name)) {
			return
		}
		seen[key] = true
		if p.Schema.Ref == "" && p.Schema.Description != "" {
			c := *p.Schema
			p.Description, c.Description = c.Description, ""
			p.Schema = &c
		}
		op.Parameters = append(op.Parameters, p)
	}

	bound := map[string]*openapi.Schema{}
	for _, b := range a.bindings {
		if b.in != "path" {
			continue
		}
		for _, p := range g.boundParams(b, validate) {
			bound[p.Name] = p.Schema
		}
	}
	for _, p := range e.params {
		s := openapi.Type("string")
		if p.schema != nil {
			s = p.schema
		}
		if bs, ok := bound[p.name]; ok {
			s = bs.NonNull()
		}
		if read, ok := a.byKey["path:"+p.name]; ok && !(read.schema.Is("string") && read.schema.Format == "" && read.schema.Pattern == "") {
			s = read.schema
		}
		add(&openapi.Parameter{Name: p.name, In: "path", Required: true, Schema: s})
	}

	for _, in := range []string{"query", "header"} {
		for _, b := range a.bindings {
			if b.in == in {
				for _, p := range g.boundParams(b, validate) {
					add(p)
				}
			}
		}
		for _, p := range a.params {
			if p.in == in {
				add(&openapi.Parameter{Name: p.name, In: in, Required: p.required, Schema: p.schema})
			}
		}
	}
}

// boundParams lists the parameters a struct bound from the path, query or
// headers holds.
func (g *generator) boundParams(b binding, validate string) []*openapi.Parameter {
	st, ok := structOf(b.t)
	if !ok {
		return nil
	}
	fields := fieldsByTag(st, b.tag)
	names := map[string]string{}
	for _, f := range fields {
		names[f.v.Name()] = f.name
	}
	var out []*openapi.Parameter
	for _, f := range fields {
		s := g.requestSchema(f.v.Type(), b.tag, validate)
		if s.Ref == "" && s.AnyOf == nil {
			c := *s
			s = &c
		}
		if doc := g.prog.Doc(f.v); doc != "" {
			s = describe(s, doc)
		}
		required := constrain(s, f.tag.Get(validate), names)
		out = append(out, &openapi.Parameter{
			Name:     f.name,
			In:       b.in,
			Required: required || b.in == "path",
			Schema:   s.NonNull(),
		})
	}

	return out
}

func (g *generator) requestBody(a *analysis, validate string) *openapi.RequestBody {
	var body *openapi.Schema
	ctype := ""
	for _, b := range a.bindings {
		switch b.in {
		case "form":
			body = g.requestSchema(b.t, b.tag, validate)
			ctype = "application/x-www-form-urlencoded"
		case "json", "xml", "yaml", "toml":
			body = g.requestSchema(b.t, "json", validate)
			ctype = bodyTypes[b.in]
		default:
			continue
		}
		break
	}

	if body == nil {
		var fields []*param
		for _, p := range a.params {
			if p.in == "form" {
				fields = append(fields, p)
			}
		}
		if len(fields) == 0 {
			return nil
		}
		body = openapi.Type("object")
		body.Properties = &openapi.Properties{}
		for _, p := range fields {
			body.Properties.Set(p.name, p.schema)
		}
		ctype = "application/x-www-form-urlencoded"
	}
	if ctype == "application/x-www-form-urlencoded" && g.hasUpload(body, 0) {
		ctype = "multipart/form-data"
	}

	return &openapi.RequestBody{
		Required: true,
		Content:  map[string]*openapi.MediaType{ctype: {Schema: body}},
	}
}

func (g *generator) hasUpload(s *openapi.Schema, depth int) bool {
	if s == nil || depth > 4 {
		return false
	}
	if name, ok := strings.CutPrefix(s.Ref, "#/components/schemas/"); ok {
		return g.hasUpload(g.schemas.Components[name], depth+1)
	}
	if s.Format == "binary" {
		return true
	}
	if g.hasUpload(s.Items, depth+1) || slices.ContainsFunc(s.AnyOf, func(x *openapi.Schema) bool { return g.hasUpload(x, depth+1) }) {
		return true
	}
	for _, key := range s.Properties.Keys() {
		p, _ := s.Properties.Get(key)
		if g.hasUpload(p, depth+1) {
			return true
		}
	}

	return false
}

func (g *generator) responsesOf(op *openapi.Operation, e entry, h handler, a *analysis) {
	type group struct {
		ctype   string
		schemas []*openapi.Schema
		seen    []string
	}
	groups := map[int]*group{}
	var order []int
	for _, r := range a.replies {
		gr := groups[r.status]
		if gr == nil {
			gr = &group{}
			groups[r.status] = gr
			order = append(order, r.status)
		}
		if gr.ctype == "" {
			gr.ctype = r.ctype
		}
		if r.schema == nil || r.ctype != gr.ctype {
			continue
		}
		key, _ := json.Marshal(r.schema)
		if !slices.Contains(gr.seen, string(key)) {
			gr.seen = append(gr.seen, string(key))
			gr.schemas = append(gr.schemas, r.schema)
		}
	}

	success := false
	for _, status := range order {
		gr := groups[status]
		res := &openapi.Response{Description: http.StatusText(status)}
		if gr.ctype != "" && len(gr.schemas) > 0 && status != http.StatusNoContent && status != http.StatusNotModified {
			body := gr.schemas[0]
			if len(gr.schemas) > 1 {
				body = &openapi.Schema{OneOf: gr.schemas}
			}
			res.Content = map[string]*openapi.MediaType{gr.ctype: {Schema: body}}
		}
		op.Responses[strconv.Itoa(status)] = res
		success = success || status < 400
	}
	if !success {
		op.Responses["200"] = &openapi.Response{Description: http.StatusText(http.StatusOK)}
	}

	errors := map[int]bool{}
	for status := range a.fwErrors {
		errors[status] = true
	}

	security := openapi.SecurityRequirement{}
	var schemes []string
	seen := map[string]bool{}
	for _, m := range concat(e.rt.mw, h.mw) {
		name, scopes := g.disc.middlewareName(m)
		if name == "" || seen[name+" "+strings.Join(scopes, " ")] {
			continue
		}
		seen[name+" "+strings.Join(scopes, " ")] = true
		for _, key := range slices.Sorted(keys(g.cfg.Middleware)) {
			if !adapter.Match(key, name) {
				continue
			}
			mc := g.cfg.Middleware[key]
			for _, status := range mc.Responses {
				errors[status] = true
			}
			if mc.Security == "" {
				continue
			}
			if _, ok := security[mc.Security]; !ok {
				schemes = append(schemes, mc.Security)
				security[mc.Security] = []string{}
			}
			if mc.Scopes {
				for _, scope := range scopes {
					if !slices.Contains(security[mc.Security], scope) {
						security[mc.Security] = append(security[mc.Security], scope)
					}
				}
			}
		}
	}
	if len(schemes) > 0 {
		op.Security = []openapi.SecurityRequirement{security}
	}

	for status := range errors {
		key := strconv.Itoa(status)
		if _, ok := op.Responses[key]; ok {
			continue
		}
		op.Responses[key] = g.errorResponse(status, e.rt.fw.errors)
	}
}

// errorResponse returns a reference to a shared response for an error the
// framework writes itself, in that framework's format.
func (g *generator) errorResponse(status int, style errorStyle) *openapi.Response {
	name := strings.NewReplacer(" ", "", "-", "", "'", "").Replace(http.StatusText(status))
	if _, ok := g.responses[name]; !ok {
		res := &openapi.Response{Description: http.StatusText(status)}
		switch style {
		case errorsMessage:
			if _, ok := g.schemas.Components["Error"]; !ok {
				g.schemas.Components["Error"] = openapi.Object("message", openapi.Type("string")).WithRequired()
			}
			res.Content = map[string]*openapi.MediaType{"application/json": {Schema: openapi.Ref("Error")}}
		case errorsText:
			res.Content = map[string]*openapi.MediaType{"text/plain": {Schema: openapi.Type("string")}}
		}
		g.responses[name] = res
	}

	return &openapi.Response{Ref: "#/components/responses/" + name}
}

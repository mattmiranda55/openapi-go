// Package markdown renders an OpenAPI document as Markdown for AI agents and
// other readers: an llms.txt index, an llms-full.txt with everything in one
// file, one page per tag and a page of shared schemas.
package markdown

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mattmiranda55/openapi-go/openapi"
)

type Options struct {
	// BaseURL goes in front of each file name in llms.txt links, such as
	// "https://example.com/api/v1/docs/". Links are relative when empty.
	BaseURL string `json:"baseUrl"`
	// Spec is the OpenAPI document's file name or URL, linked from llms.txt.
	// It's "openapi.json" when empty.
	Spec string `json:"spec"`
}

const schemasFile = "schemas.md"

// Render returns the files by name. The same document always renders to the
// same bytes.
func Render(doc *openapi.Document, opts Options) (map[string][]byte, error) {
	if opts.Spec == "" {
		opts.Spec = "openapi.json"
	}
	r := &renderer{doc: doc, opts: opts}
	groups := r.groups()

	files := map[string][]byte{}
	var full strings.Builder
	r.intro(&full)
	for _, g := range groups {
		var page strings.Builder
		r.tagPage(&page, g, 1, schemasFile)
		files[g.file] = []byte(page.String())

		full.WriteString("\n")
		r.tagPage(&full, g, 2, "")
	}

	if names := r.schemaNames(); len(names) > 0 {
		var page strings.Builder
		r.schemasPage(&page, names, 1, "")
		files[schemasFile] = []byte(page.String())

		full.WriteString("\n")
		r.schemasPage(&full, names, 2, "")
	}
	files["llms-full.txt"] = []byte(full.String())

	var index strings.Builder
	r.index(&index, groups)
	files["llms.txt"] = []byte(index.String())

	return files, nil
}

type renderer struct {
	doc  *openapi.Document
	opts Options
}

type operation struct {
	method string
	path   string
	op     *openapi.Operation
}

func (o operation) title() string {
	if o.op.Summary != "" {
		return o.op.Summary
	}

	return o.method + " " + o.path
}

type group struct {
	tag  string
	file string
	ops  []operation
}

var methodOrder = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"}

func (r *renderer) groups() []*group {
	byTag := map[string]*group{}
	var order []string
	for _, t := range r.doc.Tags {
		byTag[t.Name] = &group{tag: t.Name, file: slug(t.Name) + ".md"}
		order = append(order, t.Name)
	}

	for _, path := range slices.Sorted(keys(r.doc.Paths)) {
		item := r.doc.Paths[path]
		for _, method := range methodOrder {
			op := operationOf(item, method)
			if op == nil {
				continue
			}
			tag := "Other"
			if len(op.Tags) > 0 {
				tag = op.Tags[0]
			}
			g, ok := byTag[tag]
			if !ok {
				g = &group{tag: tag, file: slug(tag) + ".md"}
				byTag[tag] = g
				order = append(order, tag)
			}
			g.ops = append(g.ops, operation{method: method, path: path, op: op})
		}
	}

	var out []*group
	for _, tag := range order {
		if g := byTag[tag]; len(g.ops) > 0 {
			out = append(out, g)
		}
	}

	return out
}

func operationOf(item *openapi.PathItem, method string) *openapi.Operation {
	switch method {
	case "GET":
		return item.Get
	case "POST":
		return item.Post
	case "PUT":
		return item.Put
	case "PATCH":
		return item.Patch
	case "DELETE":
		return item.Delete
	case "OPTIONS":
		return item.Options
	case "HEAD":
		return item.Head
	}

	return nil
}

func (r *renderer) summary() string {
	if r.doc.Info.Description != "" {
		return oneLine(r.doc.Info.Description)
	}

	return fmt.Sprintf("Reference for the %s, version %s.", r.doc.Info.Title, r.doc.Info.Version)
}

func (r *renderer) intro(b *strings.Builder) {
	fmt.Fprintf(b, "# %s\n\n> %s\n", r.doc.Info.Title, r.summary())
	if text := r.basics(); text != "" {
		fmt.Fprintf(b, "\n%s\n", text)
	}
}

// basics describes the base URL and how to authenticate.
func (r *renderer) basics() string {
	var lines []string
	for _, s := range r.doc.Servers {
		line := fmt.Sprintf("Base URL: `%s`", s.URL)
		if s.Description != "" {
			line += " (" + s.Description + ")"
		}
		lines = append(lines, line+".")
	}
	if r.doc.Components != nil {
		for _, name := range slices.Sorted(keys(r.doc.Components.SecuritySchemes)) {
			if text := schemeText(r.doc.Components.SecuritySchemes[name]); text != "" {
				lines = append(lines, text)
			}
		}
	}

	return strings.Join(lines, "\n")
}

func schemeText(s *openapi.SecurityScheme) string {
	text := ""
	switch {
	case s.Type == "http" && strings.EqualFold(s.Scheme, "bearer"):
		text = "Authenticate with an `Authorization: Bearer <token>` header."
		if s.BearerFormat != "" {
			text += fmt.Sprintf(" Token format: %s.", s.BearerFormat)
		}
	case s.Type == "http" && strings.EqualFold(s.Scheme, "basic"):
		text = "Authenticate with HTTP basic authentication."
	case s.Type == "apiKey":
		text = fmt.Sprintf("Authenticate with an API key in the `%s` %s.", s.Name, s.In)
	case s.Type == "oauth2":
		text = "Authenticate with an OAuth 2.0 access token."
	case s.Type == "openIdConnect":
		text = "Authenticate with OpenID Connect."
	}
	if s.Description != "" {
		text = strings.TrimSpace(text + " " + oneLine(s.Description))
	}

	return text
}

func (r *renderer) index(b *strings.Builder, groups []*group) {
	r.intro(b)
	b.WriteString("\n## Endpoints\n\n")
	for _, g := range groups {
		var names []string
		for _, o := range g.ops {
			names = append(names, o.title())
		}
		fmt.Fprintf(b, "- [%s](%s%s): %s\n", g.tag, r.opts.BaseURL, g.file, strings.Join(dedupe(names), ", "))
	}
	if len(r.schemaNames()) > 0 {
		b.WriteString("\n## Reference\n\n")
		fmt.Fprintf(b, "- [Schemas](%s%s): The objects that requests and responses use\n", r.opts.BaseURL, schemasFile)
	}
	b.WriteString("\n## Optional\n\n")
	spec := r.opts.Spec
	if !strings.Contains(spec, "://") {
		spec = r.opts.BaseURL + spec
	}
	fmt.Fprintf(b, "- [OpenAPI document](%s): The OpenAPI 3.1 document these pages come from\n", spec)
	b.WriteString("- [Everything in one file](" + r.opts.BaseURL + "llms-full.txt): Every endpoint and schema on one page\n")
}

// tagPage writes one tag's operations. level is the heading level of the
// page's title. schemas is the file schema links point to, or "" for links
// within the same file.
func (r *renderer) tagPage(b *strings.Builder, g *group, level int, schemas string) {
	h := strings.Repeat("#", level)
	fmt.Fprintf(b, "%s %s\n", h, g.tag)
	if level == 1 {
		fmt.Fprintf(b, "\n> %s\n", r.summary())
		if text := r.basics(); text != "" {
			fmt.Fprintf(b, "\n%s\n", text)
		}
	}

	for _, o := range g.ops {
		r.operation(b, o, level+1, schemas)
	}
}

func (r *renderer) operation(b *strings.Builder, o operation, level int, schemas string) {
	h := strings.Repeat("#", level)
	fmt.Fprintf(b, "\n%s %s\n\n`%s %s`\n", h, o.title(), o.method, o.path)
	if o.op.Description != "" {
		fmt.Fprintf(b, "\n%s\n", o.op.Description)
	}
	if o.op.Deprecated {
		b.WriteString("\nDeprecated.\n")
	}
	if text := r.securityText(o.op); text != "" {
		fmt.Fprintf(b, "\n%s\n", text)
	}

	t := &typer{schemas: schemas, doc: r.doc}
	for _, in := range []string{"path", "query", "header", "cookie"} {
		var rows [][]string
		for _, p := range o.op.Parameters {
			if p.In != in {
				continue
			}
			rows = append(rows, []string{"`" + p.Name + "`", t.text(p.Schema), yes(p.Required), cell(p.Description)})
		}
		if len(rows) > 0 {
			fmt.Fprintf(b, "\n%s# %s parameters\n\n", h, upperFirst(in))
			table(b, []string{"Name", "Type", "Required", "Description"}, rows)
		}
	}

	if body := o.op.RequestBody; body != nil {
		fmt.Fprintf(b, "\n%s# Request body\n", h)
		for _, contentType := range slices.Sorted(keys(body.Content)) {
			s := body.Content[contentType].Schema
			fmt.Fprintf(b, "\nSend `%s`", contentType)
			if rows := t.fields(s, ""); len(rows) > 0 {
				b.WriteString(" with these fields.\n\n")
				table(b, []string{"Field", "Type", "Required", "Description"}, rows)
			} else {
				fmt.Fprintf(b, ": %s.\n", t.text(s))
			}
		}
	}

	fmt.Fprintf(b, "\n%s# Responses\n\n", h)
	var rows [][]string
	for _, status := range slices.Sorted(keys(o.op.Responses)) {
		res := r.resolve(o.op.Responses[status])
		body := "None"
		for _, contentType := range slices.Sorted(keys(res.Content)) {
			if s := res.Content[contentType].Schema; s != nil {
				body = t.text(s)
				break
			}
		}
		rows = append(rows, []string{status, body, cell(res.Description)})
	}
	table(b, []string{"Status", "Body", "Description"}, rows)
}

func (r *renderer) securityText(op *openapi.Operation) string {
	security := op.Security
	if security == nil {
		security = r.doc.Security
	}
	if len(security) == 0 {
		return ""
	}
	var scopes []string
	for _, req := range security {
		for _, name := range slices.Sorted(keys(req)) {
			scopes = append(scopes, req[name]...)
		}
	}
	scopes = dedupe(scopes)
	switch len(scopes) {
	case 0:
		return "Requires authentication."
	case 1:
		return fmt.Sprintf("Requires the `%s` scope.", scopes[0])
	}
	quoted := make([]string, len(scopes))
	for i, s := range scopes {
		quoted[i] = "`" + s + "`"
	}

	return "Requires the " + strings.Join(quoted[:len(quoted)-1], ", ") + " and " + quoted[len(quoted)-1] + " scopes."
}

// resolve follows a response $ref into components/responses.
func (r *renderer) resolve(res *openapi.Response) *openapi.Response {
	name, ok := strings.CutPrefix(res.Ref, "#/components/responses/")
	if !ok || r.doc.Components == nil {
		return res
	}
	if target, ok := r.doc.Components.Responses[name]; ok {
		return target
	}

	return res
}

func (r *renderer) schemaNames() []string {
	if r.doc.Components == nil {
		return nil
	}

	return slices.Sorted(keys(r.doc.Components.Schemas))
}

func (r *renderer) schemasPage(b *strings.Builder, names []string, level int, schemas string) {
	h := strings.Repeat("#", level)
	fmt.Fprintf(b, "%s Schemas\n", h)
	if level == 1 {
		fmt.Fprintf(b, "\n> The objects that requests and responses in the %s use.\n", r.doc.Info.Title)
	}
	t := &typer{schemas: schemas, doc: r.doc}
	for _, name := range names {
		s := r.doc.Components.Schemas[name]
		fmt.Fprintf(b, "\n%s# %s\n", h, name)
		if s.Description != "" {
			fmt.Fprintf(b, "\n%s\n", s.Description)
		}
		if rows := t.fields(s, ""); len(rows) > 0 {
			b.WriteString("\n")
			table(b, []string{"Field", "Type", "Required", "Description"}, rows)
		} else {
			fmt.Fprintf(b, "\nType: %s.\n", t.text(s))
		}
	}
}

func table(b *strings.Builder, header []string, rows [][]string) {
	b.WriteString("| " + strings.Join(header, " | ") + " |\n|")
	for range header {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, row := range rows {
		b.WriteString("| " + strings.Join(row, " | ") + " |\n")
	}
}

func yes(required bool) string {
	if required {
		return "Yes"
	}

	return "No"
}

func cell(text string) string {
	return strings.ReplaceAll(oneLine(text), "|", "\\|")
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}

// slug turns a heading into the anchor GitHub gives it, and a tag into a
// file name: "Custom Fields" is "custom-fields".
func slug(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_':
			b.WriteRune(c)
		case c == ' ':
			b.WriteRune('-')
		}
	}

	return b.String()
}

func dedupe(values []string) []string {
	var out []string
	for _, v := range values {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}

	return out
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

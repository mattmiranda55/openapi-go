package schema_test

import (
	"encoding/json"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"github.com/mattmiranda55/openapi-go/schema"
)

const source = `package app

import "time"

type Status string

const (
	StatusOpen   Status = "open"
	StatusClosed Status = "closed"
)

type Base struct {
	ID int64 ` + "`json:\"id\"`" + `
}

type Contact struct {
	Base
	Name     string            ` + "`json:\"name\"`" + `
	Email    *string           ` + "`json:\"email\"`" + `
	Status   Status            ` + "`json:\"status\"`" + `
	Tags     []string          ` + "`json:\"tags\"`" + `
	Meta     map[string]any    ` + "`json:\"meta,omitzero\"`" + `
	Company  *Company          ` + "`json:\"company,omitempty\"`" + `
	Created  time.Time         ` + "`json:\"created_at\"`" + `
	Secret   string            ` + "`json:\"-\"`" + `
	internal string
}

type Company struct {
	ID       int64      ` + "`json:\"id\"`" + `
	Contacts []Contact  ` + "`json:\"contacts\"`" + `
}

type Page[T any] struct {
	Items []T ` + "`json:\"items\"`" + `
}

var (
	contact Contact
	page    Page[Contact]
)
`

func load(t *testing.T) *types.Package {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "app.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	conf := types.Config{Importer: importer.Default()}
	pkg, err := conf.Check("app", fset, []*ast.File{file}, nil)
	if err != nil {
		t.Fatal(err)
	}

	return pkg
}

func encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func TestStructBecomesComponent(t *testing.T) {
	pkg := load(t)
	g := schema.New()

	got := encode(t, g.Schema(pkg.Scope().Lookup("contact").Type()))
	if got != `{"$ref":"#/components/schemas/Contact"}` {
		t.Fatalf("ref = %s", got)
	}

	want := `{"type":"object","properties":{` +
		`"id":{"type":"integer","format":"int64"},` +
		`"name":{"type":"string"},` +
		`"email":{"type":["string","null"]},` +
		`"status":{"type":"string","enum":["open","closed"]},` +
		`"tags":{"type":"array","items":{"type":"string"}},` +
		`"meta":{"type":"object","additionalProperties":{}},` +
		`"company":{"anyOf":[{"$ref":"#/components/schemas/Company"},{"type":"null"}]},` +
		`"created_at":{"type":"string","format":"date-time"}},` +
		`"required":["id","name","email","status","tags","created_at"]}`
	if got := encode(t, g.Components["Contact"]); got != want {
		t.Fatalf("Contact =\n%s\nwant\n%s", got, want)
	}

	want = `{"type":"object","properties":{` +
		`"id":{"type":"integer","format":"int64"},` +
		`"contacts":{"type":"array","items":{"$ref":"#/components/schemas/Contact"}}},` +
		`"required":["id","contacts"]}`
	if got := encode(t, g.Components["Company"]); got != want {
		t.Fatalf("Company =\n%s\nwant\n%s", got, want)
	}
}

func TestGenericInstanceName(t *testing.T) {
	pkg := load(t)
	g := schema.New()

	got := encode(t, g.Schema(pkg.Scope().Lookup("page").Type()))
	if got != `{"$ref":"#/components/schemas/PageContact"}` {
		t.Fatalf("ref = %s", got)
	}
}

func TestNilAsNull(t *testing.T) {
	g := schema.New()
	g.NilAsNull = true

	got := encode(t, g.Schema(types.NewSlice(types.Typ[types.String])))
	if got != `{"type":["array","null"],"items":{"type":"string"}}` {
		t.Fatalf("slice = %s", got)
	}
}

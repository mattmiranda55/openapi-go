// Package schema turns Go types, as go/types sees them, into JSON Schema. Named
// struct types become entries under components/schemas and are referenced by
// $ref, so a type used by many operations appears once.
package schema

import (
	"go/constant"
	"go/types"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/mattmiranda55/openapi-go/openapi"
)

// A Hook may supply the schema for a type before the generator looks at it,
// such as a router's paginator type with its own JSON shape. It returns false
// to let the generator carry on.
type Hook func(g *Generator, t types.Type) (*openapi.Schema, bool)

type Generator struct {
	// Components collects the schemas of named types by component name.
	Components map[string]*openapi.Schema
	// Hooks run in order for every type before the built-in rules.
	Hooks []Hook
	// Doc returns the doc comment of a struct field or type, or "".
	Doc func(obj types.Object) string
	// NilAsNull marks slices and maps nullable, for encoding/json v1, which
	// writes a nil slice or map as null. Version 2 writes [] and {}.
	NilAsNull bool

	names map[string]string // qualified type name to component name
	taken map[string]string // component name to qualified type name
}

func New() *Generator {
	return &Generator{
		Components: map[string]*openapi.Schema{},
		names:      map[string]string{},
		taken:      map[string]string{},
	}
}

// Schema returns the schema for t. Named structs are added to Components and
// returned as a $ref.
func (g *Generator) Schema(t types.Type) *openapi.Schema {
	for _, hook := range g.Hooks {
		if s, ok := hook(g, t); ok {
			return s
		}
	}
	if s, ok := wellKnown(t); ok {
		return s
	}

	switch t := t.(type) {
	case *types.Alias:
		return g.Schema(types.Unalias(t))
	case *types.Pointer:
		return openapi.Nullable(g.Schema(t.Elem()))
	case *types.Named:
		return g.named(t)
	case *types.TypeParam:
		return &openapi.Schema{}
	}

	return g.underlying(t, nil)
}

// Component adds a schema under components/schemas for a type that a hook
// describes, and returns a $ref to it. key identifies the type, so a second
// call for the same key returns the same reference without building again.
func (g *Generator) Component(key, name string, build func() *openapi.Schema) *openapi.Schema {
	if existing, ok := g.names[key]; ok {
		return openapi.Ref(existing)
	}
	for i := 2; ; i++ {
		other, ok := g.taken[name]
		if !ok || other == key {
			break
		}
		name = strings.TrimRight(name, "0123456789") + strconv.Itoa(i)
	}
	g.names[key] = name
	g.taken[name] = key
	g.Components[name] = &openapi.Schema{}
	g.Components[name] = build()

	return openapi.Ref(name)
}

// TypeName returns the short name of a type for use inside a component name,
// such as "Contact" for *models.Contact or "ContactList" for []models.Contact.
func TypeName(t types.Type) string {
	return argName(t)
}

func (g *Generator) named(t *types.Named) *openapi.Schema {
	if s, ok := marshaled(t); ok {
		return s
	}

	switch u := t.Underlying().(type) {
	case *types.Struct:
		qualified := Qualified(t)
		if name, ok := g.names[qualified]; ok {
			return openapi.Ref(name)
		}
		name := g.componentName(t)
		g.names[qualified] = name
		g.taken[name] = qualified
		g.Components[name] = &openapi.Schema{}
		s := g.Struct(u)
		s.Description = g.doc(t.Obj())
		g.Components[name] = s

		return openapi.Ref(name)
	default:
		s := g.underlying(u, t)
		if values := Enum(t); len(values) > 0 {
			s.Enum = values
		}
		s.AddDescription(g.doc(t.Obj()))

		return s
	}
}

func (g *Generator) underlying(t types.Type, named *types.Named) *openapi.Schema {
	switch t := t.(type) {
	case *types.Basic:
		return basic(t)
	case *types.Slice:
		if isByte(t.Elem()) {
			return &openapi.Schema{Type: openapi.Types{"string"}, Format: "byte"}
		}
		return g.nilable(&openapi.Schema{Type: openapi.Types{"array"}, Items: g.Schema(t.Elem())})
	case *types.Array:
		s := &openapi.Schema{Type: openapi.Types{"array"}, Items: g.Schema(t.Elem())}
		s.MinItems, s.MaxItems = openapi.Int(int(t.Len())), openapi.Int(int(t.Len()))
		return s
	case *types.Map:
		s := openapi.Type("object")
		s.AdditionalProperties = g.Schema(t.Elem())
		return g.nilable(s)
	case *types.Struct:
		return g.Struct(t)
	case *types.Interface:
		return &openapi.Schema{}
	case *types.Pointer:
		return openapi.Nullable(g.Schema(t.Elem()))
	}

	return &openapi.Schema{}
}

// Struct returns an inline object schema for a struct's JSON fields. A field
// is required unless it's tagged omitempty or omitzero, since encoding/json
// always writes the others.
func (g *Generator) Struct(st *types.Struct) *openapi.Schema {
	s := openapi.Type("object")
	s.Properties = &openapi.Properties{}
	for _, f := range Fields(st) {
		field := g.Schema(f.Var.Type())
		if f.Quoted {
			field = openapi.Type("string")
		}
		if doc := g.doc(f.Var); doc != "" {
			field = withDescription(field, doc)
		}
		s.Properties.Set(f.Name, field)
		if !f.OmitEmpty {
			s.Required = append(s.Required, f.Name)
		}
	}

	return s
}

func (g *Generator) nilable(s *openapi.Schema) *openapi.Schema {
	if g.NilAsNull {
		return openapi.Nullable(s)
	}

	return s
}

func (g *Generator) doc(obj types.Object) string {
	if g.Doc == nil {
		return ""
	}

	return g.Doc(obj)
}

// withDescription sets a description without touching a shared $ref target.
func withDescription(s *openapi.Schema, doc string) *openapi.Schema {
	if s.Ref != "" {
		return &openapi.Schema{AllOf: []*openapi.Schema{s}, Description: doc}
	}
	c := *s
	c.Description = doc

	return &c
}

// componentName picks a name for a named type: its own name, with type
// arguments appended for a generic instance, and with its package name in
// front when another package already took the name.
func (g *Generator) componentName(t *types.Named) string {
	name := t.Obj().Name()
	if args := t.TypeArgs(); args != nil {
		for i := range args.Len() {
			name += argName(args.At(i))
		}
	}
	qualified := Qualified(t)
	if other, ok := g.taken[name]; !ok || other == qualified {
		return name
	}
	if pkg := t.Obj().Pkg(); pkg != nil {
		name = exportName(pkg.Name()) + name
	}
	for i := 2; ; i++ {
		candidate := name
		if i > 2 {
			candidate += strconv.Itoa(i)
		}
		if other, ok := g.taken[candidate]; !ok || other == qualified {
			return candidate
		}
	}
}

func argName(t types.Type) string {
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		name := t.Obj().Name()
		if args := t.TypeArgs(); args != nil {
			for i := range args.Len() {
				name += argName(args.At(i))
			}
		}
		return name
	case *types.Pointer:
		return argName(t.Elem())
	case *types.Slice:
		return argName(t.Elem()) + "List"
	case *types.Map:
		return argName(t.Elem()) + "Map"
	case *types.Basic:
		return exportName(t.Name())
	}

	return "Value"
}

func exportName(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])

	return string(r)
}

// Qualified returns a type's name with its package path, such as
// "app/models.Contact", including type arguments for a generic instance.
func Qualified(t types.Type) string {
	return types.TypeString(t, nil)
}

// QualifiedName returns the package path and name of a named type without
// type arguments, such as "go.laravel.com/pagination.CursorPaginator".
func QualifiedName(t types.Type) string {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, ok := t.(*types.Named)
	if !ok {
		return ""
	}
	obj := n.Origin().Obj()
	if obj.Pkg() == nil {
		return obj.Name()
	}

	return obj.Pkg().Path() + "." + obj.Name()
}

func basic(t *types.Basic) *openapi.Schema {
	info := t.Info()
	switch {
	case info&types.IsBoolean != 0:
		return openapi.Type("boolean")
	case info&types.IsInteger != 0:
		s := openapi.Type("integer")
		switch t.Kind() {
		case types.Int32, types.Int16, types.Int8:
			s.Format = "int32"
		case types.Int64, types.Int:
			s.Format = "int64"
		}
		if info&types.IsUnsigned != 0 {
			s.Minimum = openapi.Float(0)
		}
		return s
	case info&types.IsFloat != 0:
		s := openapi.Type("number")
		if t.Kind() == types.Float32 {
			s.Format = "float"
		} else {
			s.Format = "double"
		}
		return s
	case info&types.IsString != 0:
		return openapi.Type("string")
	}

	return &openapi.Schema{}
}

func isByte(t types.Type) bool {
	b, ok := types.Unalias(t).(*types.Basic)

	return ok && b.Kind() == types.Byte
}

var known = map[string]func() *openapi.Schema{
	"time.Time":                func() *openapi.Schema { return &openapi.Schema{Type: openapi.Types{"string"}, Format: "date-time"} },
	"time.Duration":            func() *openapi.Schema { return &openapi.Schema{Type: openapi.Types{"integer"}, Format: "int64"} },
	"encoding/json.RawMessage": func() *openapi.Schema { return &openapi.Schema{} },
	"github.com/google/uuid.UUID": func() *openapi.Schema {
		return &openapi.Schema{Type: openapi.Types{"string"}, Format: "uuid"}
	},
	"net/netip.Addr":          func() *openapi.Schema { return openapi.Type("string") },
	"net/url.URL":             func() *openapi.Schema { return &openapi.Schema{Type: openapi.Types{"string"}, Format: "uri"} },
	"math/big.Int":            func() *openapi.Schema { return openapi.Type("integer") },
	"database/sql.NullString": func() *openapi.Schema { return openapi.Nullable(openapi.Type("string")) },
	"database/sql.NullInt64": func() *openapi.Schema {
		return openapi.Nullable(&openapi.Schema{Type: openapi.Types{"integer"}, Format: "int64"})
	},
	"database/sql.NullBool": func() *openapi.Schema { return openapi.Nullable(openapi.Type("boolean")) },
	"database/sql.NullTime": func() *openapi.Schema {
		return openapi.Nullable(&openapi.Schema{Type: openapi.Types{"string"}, Format: "date-time"})
	},
}

func wellKnown(t types.Type) (*openapi.Schema, bool) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil, false
	}
	build, ok := known[QualifiedName(n)]
	if !ok {
		return nil, false
	}

	return build(), true
}

// Opaque reports whether t gets a fixed schema rather than one built from its
// fields, such as time.Time or a type with its own MarshalJSON.
func Opaque(t types.Type) bool {
	if _, ok := wellKnown(t); ok {
		return true
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return false
	}
	_, ok = marshaled(n)

	return ok
}

// marshaled handles a type that writes its own JSON. A text marshaler always
// becomes a string. Any other JSON marshaler could write anything, so it gets
// an empty schema unless a hook knows its shape.
func marshaled(t *types.Named) (*openapi.Schema, bool) {
	if Implements(t, "MarshalJSON") || Implements(t, "MarshalJSONTo") {
		if Implements(t, "MarshalText") {
			return openapi.Type("string"), true
		}
		return &openapi.Schema{}, true
	}
	if Implements(t, "MarshalText") {
		s := openapi.Type("string")
		if values := Enum(t); len(values) > 0 {
			s.Enum = values
		}
		return s, true
	}

	return nil, false
}

// Implements reports whether t or *t has a method with the given name.
func Implements(t types.Type, method string) bool {
	for _, candidate := range []types.Type{t, types.NewPointer(t)} {
		obj, _, _ := types.LookupFieldOrMethod(candidate, true, nil, method)
		if _, ok := obj.(*types.Func); ok {
			return true
		}
	}

	return false
}

// Enum returns the values of the constants declared with type t in its own
// package, in source order. A type with a MarshalText method gets no values,
// since its constants don't say what it writes.
func Enum(t *types.Named) []any {
	obj := t.Obj()
	if obj.Pkg() == nil {
		return nil
	}
	if _, ok := t.Underlying().(*types.Basic); !ok {
		return nil
	}
	if Implements(t, "MarshalText") || Implements(t, "MarshalJSON") {
		return nil
	}
	scope := obj.Pkg().Scope()
	var consts []*types.Const
	for _, name := range scope.Names() {
		c, ok := scope.Lookup(name).(*types.Const)
		if ok && types.Identical(c.Type(), t) {
			consts = append(consts, c)
		}
	}
	slices.SortFunc(consts, func(a, b *types.Const) int { return int(a.Pos() - b.Pos()) })

	var values []any
	for _, c := range consts {
		if v := Value(c.Val()); v != nil && !slices.Contains(values, v) {
			values = append(values, v)
		}
	}

	return values
}

// Value converts a constant to the Go value JSON would encode it as.
func Value(v constant.Value) any {
	switch v.Kind() {
	case constant.String:
		return constant.StringVal(v)
	case constant.Bool:
		return constant.BoolVal(v)
	case constant.Int:
		if n, ok := constant.Int64Val(v); ok {
			return n
		}
	case constant.Float:
		if f, ok := constant.Float64Val(v); ok {
			return f
		}
	}

	return nil
}

// A Field is one JSON property of a struct.
type Field struct {
	Name      string
	Var       *types.Var
	OmitEmpty bool
	Quoted    bool
}

// Fields lists a struct's JSON properties as encoding/json writes them:
// unexported and "-" fields are skipped, and untagged embedded structs are
// flattened into their parent.
func Fields(st *types.Struct) []Field {
	var fields []Field
	seen := map[string]bool{}
	var walk func(st *types.Struct)
	walk = func(st *types.Struct) {
		for i := range st.NumFields() {
			v := st.Field(i)
			tag := reflect.StructTag(st.Tag(i)).Get("json")
			if tag == "-" {
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			options := strings.Split(opts, ",")
			if (v.Embedded() && name == "") || slices.Contains(options, "inline") {
				inner := types.Unalias(v.Type())
				if p, ok := inner.(*types.Pointer); ok {
					inner = types.Unalias(p.Elem())
				}
				if s, ok := inner.Underlying().(*types.Struct); ok {
					walk(s)
					continue
				}
			}
			if !v.Exported() {
				continue
			}
			if name == "" {
				name = v.Name()
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			fields = append(fields, Field{
				Name:      name,
				Var:       v,
				OmitEmpty: slices.Contains(options, "omitempty") || slices.Contains(options, "omitzero"),
				Quoted:    slices.Contains(options, "string"),
			})
		}
	}
	walk(st)

	return fields
}

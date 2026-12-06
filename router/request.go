package router

import (
	"go/types"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/schema"
)

// sourceTags name a struct field in a part of the request other than the
// body. A field with one of these and no json tag isn't read from the body.
var sourceTags = []string{"uri", "param", "params", "query", "header", "reqHeader"}

// A field is one struct field as a request reads it.
type field struct {
	name string
	v    *types.Var
	tag  reflect.StructTag
}

// fieldsByTag lists a struct's fields named by tag, or by their Go name when
// they have none, flattening embedded structs.
func fieldsByTag(st *types.Struct, tag string) []field {
	var out []field
	for i := range st.NumFields() {
		v := st.Field(i)
		t := reflect.StructTag(st.Tag(i))
		name, _, _ := strings.Cut(t.Get(tag), ",")
		if name == "-" {
			continue
		}
		if v.Embedded() && name == "" {
			if inner, ok := structOf(v.Type()); ok {
				out = append(out, fieldsByTag(inner, tag)...)
				continue
			}
		}
		if !v.Exported() {
			continue
		}
		if name == "" {
			name = v.Name()
		}
		out = append(out, field{name: name, v: v, tag: t})
	}

	return out
}

// bodyFields lists a struct's JSON fields, leaving out those only tagged for
// the path, query or headers.
func bodyFields(st *types.Struct) []field {
	tags := map[*types.Var]reflect.StructTag{}
	var walk func(st *types.Struct)
	walk = func(st *types.Struct) {
		for i := range st.NumFields() {
			tags[st.Field(i)] = reflect.StructTag(st.Tag(i))
			if inner, ok := structOf(st.Field(i).Type()); ok && st.Field(i).Embedded() {
				walk(inner)
			}
		}
	}
	walk(st)

	var out []field
	for _, f := range schema.Fields(st) {
		t := tags[f.Var]
		if _, ok := t.Lookup("json"); !ok && slices.ContainsFunc(sourceTags, func(s string) bool {
			_, ok := t.Lookup(s)
			return ok
		}) {
			continue
		}
		out = append(out, field{name: f.Name, v: f.Var, tag: t})
	}

	return out
}

func structOf(t types.Type) (*types.Struct, bool) {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	st, ok := t.Underlying().(*types.Struct)

	return st, ok
}

func hasTag(t types.Type, tag string) bool {
	st, ok := structOf(t)
	if !ok {
		return false
	}
	for i := range st.NumFields() {
		if _, ok := reflect.StructTag(st.Tag(i)).Lookup(tag); ok {
			return true
		}
		if st.Field(i).Embedded() && hasTag(st.Field(i).Type(), tag) {
			return true
		}
	}

	return false
}

func isFileHeader(t types.Type) bool {
	return schema.QualifiedName(t) == "mime/multipart.FileHeader"
}

// requestSchema describes a type a request carries, with the validator
// rules of its struct fields applied. Named structs become components.
func (g *generator) requestSchema(t types.Type, tag, validate string) *openapi.Schema {
	switch u := types.Unalias(t).(type) {
	case *types.Pointer:
		if isFileHeader(u.Elem()) {
			return binary()
		}
		return openapi.Nullable(g.requestSchema(u.Elem(), tag, validate))
	case *types.Slice:
		if b, ok := types.Unalias(u.Elem()).(*types.Basic); ok && b.Kind() == types.Byte {
			break
		}
		return &openapi.Schema{Type: openapi.Types{"array"}, Items: g.requestSchema(u.Elem(), tag, validate)}
	case *types.Named:
		st, ok := u.Underlying().(*types.Struct)
		if !ok || schema.Opaque(u) || isFileHeader(u) {
			break
		}
		key := "request " + tag + " " + validate + " " + schema.Qualified(u)
		return g.schemas.Component(key, schema.TypeName(u), func() *openapi.Schema {
			s := g.requestObject(st, tag, validate)
			s.Description = g.prog.Doc(u.Obj())
			return s
		})
	case *types.Struct:
		return g.requestObject(u, tag, validate)
	}
	if isFileHeader(t) {
		return binary()
	}

	return g.schemas.Schema(t)
}

func (g *generator) requestObject(st *types.Struct, tag, validate string) *openapi.Schema {
	var fields []field
	if tag == "json" {
		fields = bodyFields(st)
	} else {
		fields = fieldsByTag(st, tag)
	}
	names := map[string]string{}
	for _, f := range fields {
		names[f.v.Name()] = f.name
	}

	obj := openapi.Type("object")
	obj.Properties = &openapi.Properties{}
	for _, f := range fields {
		prop := g.requestSchema(f.v.Type(), tag, validate)
		if prop.Ref == "" && prop.AnyOf == nil {
			c := *prop
			prop = &c
		}
		if doc := g.prog.Doc(f.v); doc != "" {
			prop = describe(prop, doc)
		}
		required := constrain(prop, f.tag.Get(validate), names)
		obj.Properties.Set(f.name, prop)
		if required {
			obj.Required = append(obj.Required, f.name)
		}
	}

	return obj
}

// describe adds a description without changing a shared $ref target.
func describe(s *openapi.Schema, doc string) *openapi.Schema {
	if s.Ref != "" {
		return &openapi.Schema{AllOf: []*openapi.Schema{s}, Description: doc}
	}
	s.AddDescription(doc)

	return s
}

// target returns the part of a schema that constraints go on: the schema
// itself, or the non-null branch of a nullable anyOf.
func target(s *openapi.Schema) *openapi.Schema {
	if len(s.AnyOf) == 2 && s.AnyOf[1].Is("null") && s.AnyOf[0].Ref == "" {
		return s.AnyOf[0]
	}

	return s
}

func kindOf(s *openapi.Schema) string {
	t := target(s)
	if t.Format == "binary" {
		return "file"
	}
	for _, name := range t.Type {
		if name != "null" {
			return name
		}
	}

	return ""
}

var patterns = map[string]string{
	"alpha":            "^[a-zA-Z]+$",
	"alphanum":         "^[a-zA-Z0-9]+$",
	"alphaunicode":     `^[\p{L}]+$`,
	"alphanumunicode":  `^[\p{L}\p{N}]+$`,
	"numeric":          `^[-+]?[0-9]+(?:\.[0-9]+)?$`,
	"number":           "^[0-9]+$",
	"hexadecimal":      "^(0[xX])?[0-9a-fA-F]+$",
	"hexcolor":         "^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$",
	"e164":             `^\+[1-9]?[0-9]{7,14}$`,
	"ulid":             "^[0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{26}$",
	"iso3166_1_alpha2": "^[A-Z]{2}$",
	"iso3166_1_alpha3": "^[A-Z]{3}$",
	"iso4217":          "^[A-Z]{3}$",
	"jwt":              `^[A-Za-z0-9-_]+\.[A-Za-z0-9-_]+\.[A-Za-z0-9-_]*$`,
}

var formats = map[string]string{
	"email":            "email",
	"url":              "uri",
	"uri":              "uri",
	"http_url":         "uri",
	"https_url":        "uri",
	"uuid":             "uuid",
	"uuid3":            "uuid",
	"uuid4":            "uuid",
	"uuid5":            "uuid",
	"uuid_rfc4122":     "uuid",
	"uuid4_rfc4122":    "uuid",
	"ipv4":             "ipv4",
	"ip4_addr":         "ipv4",
	"ipv6":             "ipv6",
	"ip6_addr":         "ipv6",
	"hostname":         "hostname",
	"hostname_rfc1123": "hostname",
	"fqdn":             "hostname",
}

var notes = map[string]string{
	"ip":        "An IPv4 or IPv6 address.",
	"ip_addr":   "An IPv4 or IPv6 address.",
	"cidr":      "A CIDR block, such as 10.0.0.0/8.",
	"lowercase": "Lowercase only.",
	"uppercase": "Uppercase only.",
	"json":      "A JSON document.",
	"base64":    "Base64 encoded.",
	"timezone":  "An IANA time zone name, such as America/Chicago.",
	"boolean":   "A boolean, such as true or 0.",
}

var comparisons = map[string]string{
	"eqfield":  "Must match",
	"nefield":  "Must differ from",
	"gtfield":  "Must be greater than",
	"gtefield": "Must be at least",
	"ltfield":  "Must be less than",
	"ltefield": "Must be at most",
}

// constrain applies go-playground/validator rules, as written in a struct
// tag, to a field's schema. It reports whether the field is required.
func constrain(s *openapi.Schema, rules string, names map[string]string) bool {
	if rules == "" {
		return false
	}
	required, sometimes := false, false
	cur := s
	for _, rule := range strings.Split(rules, ",") {
		if strings.Contains(rule, "|") {
			continue
		}
		name, arg, _ := strings.Cut(rule, "=")
		switch name {
		case "dive":
			items := target(cur).Items
			if items == nil {
				return required
			}
			if items.Ref == "" {
				c := *items
				items = &c
				target(cur).Items = items
			}
			cur = items
			continue
		case "keys", "endkeys":
			return required
		case "required":
			if cur == s {
				required = true
			}
			continue
		case "required_if", "required_unless", "required_with", "required_with_all", "required_without", "required_without_all":
			sometimes = true
			continue
		}
		rule1(cur, name, arg, names)
	}
	if sometimes && !required {
		s.AddDescription("Required in some cases.")
	}

	return required
}

func rule1(s *openapi.Schema, name, arg string, names map[string]string) {
	t := target(s)
	if t.Ref != "" {
		t = s
	}
	num := func() (float64, bool) {
		v, err := strconv.ParseFloat(arg, 64)
		return v, err == nil
	}
	size := func(min, max *float64, exclusive bool) {
		k := kindOf(s)
		if k == "integer" || k == "number" {
			if exclusive {
				t.ExclusiveMinimum, t.ExclusiveMaximum = orKeep(min, t.ExclusiveMinimum), orKeep(max, t.ExclusiveMaximum)
				return
			}
			t.Minimum, t.Maximum = orKeep(min, t.Minimum), orKeep(max, t.Maximum)
			return
		}
		lo, hi := toInt(min, exclusive, 1), toInt(max, exclusive, -1)
		switch k {
		case "string":
			t.MinLength, t.MaxLength = orKeepInt(lo, t.MinLength), orKeepInt(hi, t.MaxLength)
		case "array":
			t.MinItems, t.MaxItems = orKeepInt(lo, t.MinItems), orKeepInt(hi, t.MaxItems)
		case "object":
			t.MinProperties, t.MaxProperties = orKeepInt(lo, t.MinProperties), orKeepInt(hi, t.MaxProperties)
		}
	}

	switch name {
	case "min", "gte":
		if v, ok := num(); ok {
			size(&v, nil, false)
		}
	case "max", "lte":
		if v, ok := num(); ok {
			size(nil, &v, false)
		}
	case "gt":
		if v, ok := num(); ok {
			size(&v, nil, true)
		}
	case "lt":
		if v, ok := num(); ok {
			size(nil, &v, true)
		}
	case "len":
		if v, ok := num(); ok {
			size(&v, &v, false)
		}
	case "eq":
		if v := typed(arg, kindOf(s)); v != nil {
			t.Const = v
		}
	case "ne":
		if v := typed(arg, kindOf(s)); v != nil {
			t.Not = &openapi.Schema{Const: v}
		}
	case "oneof":
		var values []any
		for _, word := range splitOneOf(arg) {
			if v := typed(word, kindOf(s)); v != nil {
				values = append(values, v)
			}
		}
		if len(values) > 0 {
			t.Enum = values
		}
	case "unique":
		t.UniqueItems = true
	case "datetime":
		t.AddDescription("Uses the Go time layout " + arg + ".")
	case "contains":
		t.AddDescription("Contains " + arg + ".")
	case "startswith":
		t.Pattern = "^" + regexp.QuoteMeta(arg)
	case "endswith":
		t.Pattern = regexp.QuoteMeta(arg) + "$"
	default:
		if f, ok := formats[name]; ok {
			t.Format = f
		} else if p, ok := patterns[name]; ok {
			t.Pattern = p
		} else if n, ok := notes[name]; ok {
			t.AddDescription(n)
		} else if c, ok := comparisons[name]; ok {
			other := names[arg]
			if other == "" {
				other = arg
			}
			t.AddDescription(c + " " + other + ".")
		}
	}
}

func orKeep(v, old *float64) *float64 {
	if v != nil {
		return v
	}

	return old
}

func orKeepInt(v, old *int) *int {
	if v != nil {
		return v
	}

	return old
}

// toInt turns a bound into a length, moving an exclusive bound by one.
func toInt(v *float64, exclusive bool, step int) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	if exclusive {
		n += step
	}

	return &n
}

// splitOneOf splits oneof's values on spaces, keeping single-quoted values
// whole.
func splitOneOf(arg string) []string {
	var out []string
	for arg != "" {
		arg = strings.TrimLeft(arg, " ")
		if arg == "" {
			break
		}
		if arg[0] == '\'' {
			end := strings.IndexByte(arg[1:], '\'')
			if end < 0 {
				out = append(out, arg[1:])
				break
			}
			out = append(out, arg[1:end+1])
			arg = arg[end+2:]
			continue
		}
		word, rest, _ := strings.Cut(arg, " ")
		out = append(out, word)
		arg = rest
	}

	return out
}

func typed(v, kind string) any {
	switch kind {
	case "integer":
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			return n
		}
		return nil
	case "number":
		if n, err := strconv.ParseFloat(v, 64); err == nil {
			return n
		}
		return nil
	case "boolean":
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
		return nil
	}

	return v
}

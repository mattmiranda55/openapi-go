package openapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
)

// Schema is the subset of JSON Schema 2020-12 that OpenAPI 3.1 documents use.
type Schema struct {
	Ref                  string      `json:"$ref,omitempty"`
	Type                 Types       `json:"type,omitempty"`
	Format               string      `json:"format,omitempty"`
	Title                string      `json:"title,omitempty"`
	Description          string      `json:"description,omitempty"`
	Enum                 []any       `json:"enum,omitempty"`
	Const                any         `json:"const,omitempty"`
	Default              any         `json:"default,omitempty"`
	Properties           *Properties `json:"properties,omitempty"`
	Required             []string    `json:"required,omitempty"`
	AdditionalProperties *Schema     `json:"additionalProperties,omitempty"`
	Items                *Schema     `json:"items,omitempty"`
	MinLength            *int        `json:"minLength,omitempty"`
	MaxLength            *int        `json:"maxLength,omitempty"`
	Pattern              string      `json:"pattern,omitempty"`
	Minimum              *float64    `json:"minimum,omitempty"`
	Maximum              *float64    `json:"maximum,omitempty"`
	ExclusiveMinimum     *float64    `json:"exclusiveMinimum,omitempty"`
	ExclusiveMaximum     *float64    `json:"exclusiveMaximum,omitempty"`
	MultipleOf           *float64    `json:"multipleOf,omitempty"`
	MinItems             *int        `json:"minItems,omitempty"`
	MaxItems             *int        `json:"maxItems,omitempty"`
	UniqueItems          bool        `json:"uniqueItems,omitempty"`
	MinProperties        *int        `json:"minProperties,omitempty"`
	MaxProperties        *int        `json:"maxProperties,omitempty"`
	AllOf                []*Schema   `json:"allOf,omitempty"`
	AnyOf                []*Schema   `json:"anyOf,omitempty"`
	OneOf                []*Schema   `json:"oneOf,omitempty"`
	Not                  *Schema     `json:"not,omitempty"`
	ReadOnly             bool        `json:"readOnly,omitempty"`
	WriteOnly            bool        `json:"writeOnly,omitempty"`
	Deprecated           bool        `json:"deprecated,omitempty"`
	Examples             []any       `json:"examples,omitempty"`
}

// Types holds a schema's type keyword. It encodes as a bare string when it
// holds one type, and as a list for a nullable type such as ["string", "null"].
type Types []string

func (t Types) MarshalJSON() ([]byte, error) {
	if len(t) == 1 {
		return json.Marshal(t[0])
	}

	return json.Marshal([]string(t))
}

func (t *Types) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		var name string
		if err := json.Unmarshal(data, &name); err != nil {
			return err
		}
		*t = Types{name}

		return nil
	}

	return json.Unmarshal(data, (*[]string)(t))
}

func Ref(name string) *Schema {
	return &Schema{Ref: "#/components/schemas/" + name}
}

func Type(name string) *Schema {
	return &Schema{Type: Types{name}}
}

func Int(n int) *int { return &n }

func Float(n float64) *float64 { return &n }

// Nullable returns a schema that also accepts null. A plain schema gets "null"
// added to its type list. A reference or a schema without a type is wrapped in
// anyOf, because a $ref can't carry a type of its own.
func Nullable(s *Schema) *Schema {
	if s.IsNullable() {
		return s
	}
	if s.Ref == "" && len(s.Type) > 0 {
		c := *s
		c.Type = append(slices.Clone(s.Type), "null")
		if c.Enum != nil {
			c.Enum = append(slices.Clone(c.Enum), nil)
		}

		return &c
	}

	return &Schema{AnyOf: []*Schema{s, Type("null")}}
}

func (s *Schema) IsNullable() bool {
	if slices.Contains(s.Type, "null") {
		return true
	}

	return slices.ContainsFunc(s.AnyOf, func(a *Schema) bool { return slices.Equal(a.Type, Types{"null"}) })
}

// NonNull returns the schema without its null alternative.
func (s *Schema) NonNull() *Schema {
	if len(s.AnyOf) == 2 && slices.Equal(s.AnyOf[1].Type, Types{"null"}) {
		return s.AnyOf[0]
	}
	if len(s.Type) > 1 && slices.Contains(s.Type, "null") {
		c := *s
		c.Type = slices.DeleteFunc(slices.Clone(s.Type), func(t string) bool { return t == "null" })
		if c.Enum != nil {
			c.Enum = slices.DeleteFunc(slices.Clone(c.Enum), func(v any) bool { return v == nil })
		}

		return &c
	}

	return s
}

// Is reports whether the schema's type list holds name.
func (s *Schema) Is(name string) bool {
	return slices.Contains(s.Type, name)
}

// AddDescription appends a sentence to the schema's description.
func (s *Schema) AddDescription(text string) {
	if text == "" {
		return
	}
	if s.Description == "" {
		s.Description = text

		return
	}
	s.Description += " " + text
}

// Properties keeps an object's properties in the order they were added, which
// for a struct is the order its fields are declared.
type Properties struct {
	keys   []string
	values map[string]*Schema
}

func (p *Properties) Set(name string, s *Schema) {
	if p.values == nil {
		p.values = map[string]*Schema{}
	}
	if _, ok := p.values[name]; !ok {
		p.keys = append(p.keys, name)
	}
	p.values[name] = s
}

func (p *Properties) Get(name string) (*Schema, bool) {
	if p == nil {
		return nil, false
	}
	s, ok := p.values[name]

	return s, ok
}

func (p *Properties) Keys() []string {
	if p == nil {
		return nil
	}

	return slices.Clone(p.keys)
}

func (p *Properties) Len() int {
	if p == nil {
		return 0
	}

	return len(p.keys)
}

func (p *Properties) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, key := range p.keys {
		if i > 0 {
			buf.WriteByte(',')
		}
		name, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		buf.Write(name)
		buf.WriteByte(':')
		value, err := json.Marshal(p.values[key])
		if err != nil {
			return nil, err
		}
		buf.Write(value)
	}
	buf.WriteByte('}')

	return buf.Bytes(), nil
}

// UnmarshalJSON keeps the properties in the order the document lists them.
func (p *Properties) UnmarshalJSON(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil {
		return err
	} else if tok != json.Delim('{') {
		return fmt.Errorf("properties: expected an object, got %v", tok)
	}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		s := &Schema{}
		if err := dec.Decode(s); err != nil {
			return err
		}
		p.Set(tok.(string), s)
	}
	_, err := dec.Token()

	return err
}

// Object builds an object schema from name and schema pairs, in order.
func Object(props ...any) *Schema {
	s := Type("object")
	s.Properties = &Properties{}
	for i := 0; i+1 < len(props); i += 2 {
		s.Properties.Set(props[i].(string), props[i+1].(*Schema))
	}

	return s
}

// WithRequired marks every property required and returns the schema.
func (s *Schema) WithRequired() *Schema {
	s.Required = s.Properties.Keys()

	return s
}

// MarshalJSON writes an empty scope list as [] rather than null.
func (r SecurityRequirement) MarshalJSON() ([]byte, error) {
	out := make(map[string][]string, len(r))
	for name, scopes := range r {
		if scopes == nil {
			scopes = []string{}
		}
		out[name] = scopes
	}

	return json.Marshal(out)
}

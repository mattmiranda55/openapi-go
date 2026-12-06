package markdown

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mattmiranda55/openapi-go/openapi"
)

// typer describes schemas in words. schemas is the file that links to a
// component point at, or "" when the components are on the same page.
type typer struct {
	schemas string
	doc     *openapi.Document
}

func (t *typer) link(ref string) string {
	name := strings.TrimPrefix(ref, "#/components/schemas/")

	return fmt.Sprintf("[%s](%s#%s)", name, t.schemas, slug(name))
}

// text is a short description of a schema's type, for a table cell.
func (t *typer) text(s *openapi.Schema) string {
	if s == nil {
		return "Any"
	}
	if s.Ref != "" {
		return t.link(s.Ref)
	}
	if s.IsNullable() {
		return t.text(s.NonNull()) + " or null"
	}
	if len(s.OneOf) > 0 {
		return t.join(s.OneOf, " or ")
	}
	if len(s.AnyOf) > 0 {
		return t.join(s.AnyOf, " or ")
	}
	if len(s.AllOf) > 0 {
		return t.join(s.AllOf, " and ")
	}

	text := "Any"
	switch {
	case s.Is("array"):
		text = "Array of " + t.text(s.Items)
	case s.Is("object") && s.Properties.Len() > 0:
		var parts []string
		for _, key := range s.Properties.Keys() {
			prop, _ := s.Properties.Get(key)
			parts = append(parts, fmt.Sprintf("`%s` (%s)", key, t.text(prop)))
		}
		text = "Object with " + strings.Join(parts, ", ")
	case s.Is("object") && s.AdditionalProperties != nil:
		text = "Map of string to " + t.text(s.AdditionalProperties)
	case s.Is("object"):
		text = "Object"
	case len(s.Type) > 0:
		text = strings.Join(s.Type, " or ")
	}
	if s.Format != "" {
		text += " (" + s.Format + ")"
	}
	if len(s.Enum) > 0 {
		text += ", one of " + values(s.Enum)
	}
	if s.Const != nil {
		text += ", always " + value(s.Const)
	}

	return text
}

func (t *typer) join(schemas []*openapi.Schema, sep string) string {
	parts := make([]string, len(schemas))
	for i, s := range schemas {
		parts[i] = t.text(s)
	}

	return strings.Join(parts, sep)
}

// fields lists an inline object's properties as table rows, with nested inline
// objects flattened under dotted names. It returns nil for anything else.
func (t *typer) fields(s *openapi.Schema, prefix string) [][]string {
	s = s.NonNull()
	if s.Ref != "" || s.Properties.Len() == 0 {
		return nil
	}

	var rows [][]string
	for _, key := range s.Properties.Keys() {
		prop, _ := s.Properties.Get(key)
		name := prefix + key
		inner := prop.NonNull()

		var nested [][]string
		typeText := t.text(prop)
		switch {
		case inner.Ref == "" && inner.Properties.Len() > 0:
			nested = t.fields(inner, name+".")
			typeText = "Object"
			if prop.IsNullable() {
				typeText += " or null"
			}
		case inner.Is("array") && inner.Items != nil && inner.Items.Ref == "" && inner.Items.Properties.Len() > 0:
			nested = t.fields(inner.Items, name+"[].")
			typeText = "Array of objects"
			if prop.IsNullable() {
				typeText += " or null"
			}
		}

		rows = append(rows, []string{"`" + name + "`", typeText, yes(slices.Contains(s.Required, key)), cell(describe(prop))})
		rows = append(rows, nested...)
	}

	return rows
}

// describe joins a schema's description with its constraints in words.
func describe(s *openapi.Schema) string {
	inner := s.NonNull()
	parts := []string{}
	if s.Description != "" {
		parts = append(parts, sentence(s.Description))
	} else if inner.Description != "" {
		parts = append(parts, sentence(inner.Description))
	}
	parts = append(parts, constraints(inner)...)
	if inner.Is("array") && inner.Items != nil && inner.Items.Ref == "" {
		if each := constraints(inner.Items); len(each) > 0 {
			parts = append(parts, "Each item: "+strings.Join(each, " "))
		}
	}

	return strings.Join(parts, " ")
}

func constraints(s *openapi.Schema) []string {
	var out []string
	out = append(out, bounds(s.MinLength, s.MaxLength, "characters")...)
	if s.Minimum != nil {
		out = append(out, "Minimum "+number(*s.Minimum)+".")
	}
	if s.Maximum != nil {
		out = append(out, "Maximum "+number(*s.Maximum)+".")
	}
	if s.ExclusiveMinimum != nil {
		out = append(out, "Greater than "+number(*s.ExclusiveMinimum)+".")
	}
	if s.ExclusiveMaximum != nil {
		out = append(out, "Less than "+number(*s.ExclusiveMaximum)+".")
	}
	if s.MultipleOf != nil {
		out = append(out, "Multiple of "+number(*s.MultipleOf)+".")
	}
	out = append(out, bounds(s.MinItems, s.MaxItems, "items")...)
	if s.UniqueItems {
		out = append(out, "Items must be distinct.")
	}
	if s.MinProperties != nil {
		out = append(out, fmt.Sprintf("At least %d entries.", *s.MinProperties))
	}
	if s.MaxProperties != nil {
		out = append(out, fmt.Sprintf("At most %d entries.", *s.MaxProperties))
	}
	if s.Pattern != "" {
		out = append(out, "Matches `"+s.Pattern+"`.")
	}
	if s.Default != nil {
		out = append(out, "Defaults to "+value(s.Default)+".")
	}
	if s.ReadOnly {
		out = append(out, "Read only.")
	}
	if s.WriteOnly {
		out = append(out, "Write only.")
	}
	if s.Deprecated {
		out = append(out, "Deprecated.")
	}

	return out
}

func bounds(minimum, maximum *int, unit string) []string {
	if minimum != nil && maximum != nil && *minimum == *maximum {
		return []string{fmt.Sprintf("Exactly %d %s.", *minimum, unit)}
	}
	var out []string
	if minimum != nil {
		out = append(out, fmt.Sprintf("At least %d %s.", *minimum, unit))
	}
	if maximum != nil {
		out = append(out, fmt.Sprintf("At most %d %s.", *maximum, unit))
	}

	return out
}

func sentence(text string) string {
	text = oneLine(text)
	if strings.HasSuffix(text, ".") || strings.HasSuffix(text, "?") || strings.HasSuffix(text, "!") {
		return text
	}

	return text + "."
}

func number(f float64) string {
	return strconv.FormatFloat(f, 'f', -1, 64)
}

func values(vs []any) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = value(v)
	}

	return strings.Join(parts, ", ")
}

func value(v any) string {
	if s, ok := v.(string); ok {
		return "`" + s + "`"
	}
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}

	return "`" + string(data) + "`"
}

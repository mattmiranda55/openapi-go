package laravel

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/types"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/tools/go/types/typeutil"

	"github.com/mattmiranda55/openapi-go/internal/naming"
	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/schema"
)

// A fieldRule is one rule applied to a field, as written in Rules.
type fieldRule struct {
	Key         string
	Call        *ast.CallExpr
	TypeArgs    []types.Type
	Conditional bool
	Info        *types.Info
}

type fieldRules struct {
	Rules []fieldRule
	Each  []fieldRule
}

// rulesOf reads the rule.Field calls in t's Rules method, and any passed
// inline to ValidateInto or QueryInto, keyed by the struct field they name.
func (g *generator) rulesOf(t types.Type, inline []ruleSource) map[*types.Var]*fieldRules {
	sources := slices.Clone(inline)
	if _, decl := g.prog.Method(t, "Rules"); decl != nil {
		info := g.prog.Info(decl)
		ast.Inspect(decl.Body, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				sources = append(sources, ruleSource{Call: c, Info: info})
			}
			return true
		})
	}

	out := map[*types.Var]*fieldRules{}
	for _, src := range sources {
		fn, ok := typeutil.Callee(src.Info, src.Call).(*types.Func)
		if !ok || funcKey(fn) != pkgRule+".Field" || len(src.Call.Args) == 0 {
			continue
		}
		field := fieldVar(src.Info, src.Call.Args[0])
		if field == nil {
			continue
		}
		fr := out[field]
		if fr == nil {
			fr = &fieldRules{}
			out[field] = fr
		}
		for _, e := range src.Call.Args[1:] {
			parseRule(src.Info, e, false, fr, false)
		}
	}

	return out
}

// fieldVar returns the field that &f.Name points at.
func fieldVar(info *types.Info, e ast.Expr) *types.Var {
	u, ok := ast.Unparen(e).(*ast.UnaryExpr)
	if !ok {
		return nil
	}
	sel, ok := ast.Unparen(u.X).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	v, _ := info.Uses[sel.Sel].(*types.Var)

	return v
}

func parseRule(info *types.Info, e ast.Expr, conditional bool, fr *fieldRules, each bool) {
	add := func(r fieldRule) {
		r.Conditional, r.Info = conditional, info
		if each {
			fr.Each = append(fr.Each, r)
		} else {
			fr.Rules = append(fr.Rules, r)
		}
	}

	switch e := ast.Unparen(e).(type) {
	case *ast.SelectorExpr:
		if v, ok := info.Uses[e.Sel].(*types.Var); ok && v.Pkg() != nil && v.Parent() == v.Pkg().Scope() {
			add(fieldRule{Key: v.Pkg().Path() + "." + v.Name()})
		}
	case *ast.CallExpr:
		fn, ok := typeutil.Callee(info, e).(*types.Func)
		if !ok {
			return
		}
		if fn.Signature().Recv() != nil {
			// A chained setting such as .Message(...) or .Ignore(...).
			if sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr); ok {
				parseRule(info, sel.X, conditional, fr, each)
			}
			return
		}
		key := funcKey(fn)
		switch key {
		case pkgRule + ".When":
			for _, arg := range e.Args[min(1, len(e.Args)):] {
				parseRule(info, arg, true, fr, each)
			}
		case pkgRule + ".Each":
			for _, arg := range e.Args {
				parseRule(info, arg, conditional, fr, true)
			}
		case pkgRule + ".Message":
			if len(e.Args) > 0 {
				parseRule(info, e.Args[0], conditional, fr, each)
			}
		default:
			r := fieldRule{Key: key, Call: e}
			fun := ast.Unparen(e.Fun)
			if ix, ok := fun.(*ast.IndexExpr); ok {
				fun = ix.X
			}
			var id *ast.Ident
			switch f := fun.(type) {
			case *ast.Ident:
				id = f
			case *ast.SelectorExpr:
				id = f.Sel
			}
			if inst, ok := info.Instances[id]; ok && id != nil {
				for i := range inst.TypeArgs.Len() {
					r.TypeArgs = append(r.TypeArgs, inst.TypeArgs.At(i))
				}
			}
			add(r)
		}
	}
}

// requestObject describes a form struct as a request body object, with its
// rules applied to each property.
func (g *generator) requestObject(t types.Type, inline []ruleSource) *openapi.Schema {
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return g.schemas.Schema(t)
	}
	rules := g.rulesOf(t, inline)
	obj := openapi.Type("object")
	obj.Properties = &openapi.Properties{}
	fields := schema.Fields(st)
	for _, f := range fields {
		g.jsonNames[f.Var] = f.Name
	}
	for _, f := range fields {
		prop, sometimes := g.requestField(f.Var.Type())
		if doc := g.prog.Doc(f.Var); doc != "" {
			prop.AddDescription(doc)
		}
		required := false
		if fr := rules[f.Var]; fr != nil {
			required = g.applyRules(prop, fr, f)
			if hasRule(fr.Rules, pkgRule+".Confirmed") {
				confirm := *prop
				confirm.Description = "Must match " + f.Name + "."
				obj.Properties.Set(f.Name, prop)
				obj.Properties.Set(f.Name+"_confirmation", &confirm)
				if required {
					obj.Required = append(obj.Required, f.Name, f.Name+"_confirmation")
				}
				continue
			}
		}
		obj.Properties.Set(f.Name, prop)
		if required && !sometimes {
			obj.Required = append(obj.Required, f.Name)
		}
	}

	return obj
}

// requestField describes one form field's type. A struct with its own Rules
// method is described inline with those rules, since its rules belong to
// requests. sometimes reports a validation.Sometimes field, which is never
// required.
func (g *generator) requestField(t types.Type) (*openapi.Schema, bool) {
	t = types.Unalias(t)
	if schema.QualifiedName(t) == pkgValidation+".Sometimes" {
		if n, ok := t.(*types.Named); ok {
			s, _ := g.requestField(n.TypeArgs().At(0))
			return s, true
		}
	}
	switch u := t.(type) {
	case *types.Pointer:
		s, sometimes := g.requestField(u.Elem())
		return openapi.Nullable(s), sometimes
	case *types.Slice:
		if hasRules(g, u.Elem()) {
			s, _ := g.requestField(u.Elem())
			return &openapi.Schema{Type: openapi.Types{"array"}, Items: s}, false
		}
	case *types.Named:
		if hasRules(g, u) {
			return g.requestObject(u, nil), false
		}
	}

	s := g.schemas.Schema(t)
	if s.Ref == "" && s.AnyOf == nil {
		c := *s
		s = &c
	}

	return s, false
}

func hasRules(g *generator, t types.Type) bool {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	if _, ok := t.Underlying().(*types.Struct); !ok {
		return false
	}
	fn, _ := g.prog.Method(t, "Rules")

	return fn != nil
}

func hasRule(rules []fieldRule, key string) bool {
	return slices.ContainsFunc(rules, func(r fieldRule) bool { return r.Key == key })
}

// applyRules narrows a field's schema with its rules and reports whether the
// field is required.
func (g *generator) applyRules(s *openapi.Schema, fr *fieldRules, f schema.Field) bool {
	required := false
	conditional := false
	for _, r := range fr.Rules {
		if r.Key == pkgRule+".Required" {
			if r.Conditional {
				conditional = true
			} else {
				required = true
			}
			continue
		}
		g.applyRule(s, r, f)
	}
	if len(fr.Each) > 0 {
		if items := target(s).Items; items != nil {
			if items.Ref == "" {
				c := *items
				items = &c
				target(s).Items = items
			}
			for _, r := range fr.Each {
				if r.Key == pkgRule+".Distinct" {
					target(s).UniqueItems = true
					continue
				}
				if r.Key != pkgRule+".Required" {
					g.applyRule(items, r, f)
				}
			}
		}
	}
	if conditional && !required {
		s.AddDescription("Required in some cases.")
	}

	return required
}

// target returns the part of a schema that constraints go on: the schema
// itself, or the non-null branch of a nullable anyOf.
func target(s *openapi.Schema) *openapi.Schema {
	if len(s.AnyOf) == 2 && s.AnyOf[1].Is("null") && s.AnyOf[0].Ref == "" {
		return s.AnyOf[0]
	}

	return s
}

func kind(s *openapi.Schema) string {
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

func (g *generator) applyRule(s *openapi.Schema, r fieldRule, f schema.Field) {
	t := target(s)
	if t.Ref != "" {
		t = s
	}
	num := func(i int) (float64, bool) {
		if r.Call == nil || i >= len(r.Call.Args) {
			return 0, false
		}
		tv, ok := r.Info.Types[r.Call.Args[i]]
		if !ok || tv.Value == nil {
			return 0, false
		}
		v, ok := constant.Float64Val(constant.ToFloat(tv.Value))
		return v, ok
	}
	str := func(i int) string {
		if r.Call == nil || i >= len(r.Call.Args) {
			return ""
		}
		if tv, ok := r.Info.Types[r.Call.Args[i]]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
			return constant.StringVal(tv.Value)
		}
		return ""
	}
	strs := func() []string {
		var out []string
		for i := range r.Call.Args {
			if v := str(i); v != "" {
				out = append(out, v)
			}
		}
		return out
	}
	other := func() string {
		if r.Call == nil || len(r.Call.Args) == 0 {
			return ""
		}
		if v := fieldVar(r.Info, r.Call.Args[0]); v != nil {
			return g.jsonName(v)
		}
		return ""
	}
	size := func(min, max *float64) {
		switch kind(s) {
		case "string":
			if min != nil {
				t.MinLength = openapi.Int(int(*min))
			}
			if max != nil {
				t.MaxLength = openapi.Int(int(*max))
			}
		case "integer", "number":
			if min != nil {
				t.Minimum = min
			}
			if max != nil {
				t.Maximum = max
			}
		case "array":
			if min != nil {
				t.MinItems = openapi.Int(int(*min))
			}
			if max != nil {
				t.MaxItems = openapi.Int(int(*max))
			}
		case "object":
			if min != nil {
				t.MinProperties = openapi.Int(int(*min))
			}
			if max != nil {
				t.MaxProperties = openapi.Int(int(*max))
			}
		case "file":
			if min != nil {
				t.AddDescription(fmt.Sprintf("At least %s KB.", formatNum(*min)))
			}
			if max != nil {
				t.AddDescription(fmt.Sprintf("At most %s KB.", formatNum(*max)))
			}
		}
	}

	switch r.Key {
	case pkgRule + ".Min":
		if v, ok := num(0); ok {
			size(&v, nil)
		}
	case pkgRule + ".Max":
		if v, ok := num(0); ok {
			size(nil, &v)
		}
	case pkgRule + ".Between":
		lo, ok1 := num(0)
		hi, ok2 := num(1)
		if ok1 && ok2 {
			size(&lo, &hi)
		}
	case pkgRule + ".Size":
		if v, ok := num(0); ok {
			size(&v, &v)
		}
	case pkgRule + ".In":
		if values := g.enumArgs(r); values != nil {
			if kind(s) == "array" && t.Items != nil {
				items := *t.Items
				items.Enum = values
				t.Items = &items
			} else {
				t.Enum = values
				if s.IsNullable() && t == s {
					t.Enum = append(t.Enum, nil)
				}
			}
		}
	case pkgRule + ".NotIn":
		if values := g.enumArgs(r); values != nil {
			t.Not = &openapi.Schema{Enum: values}
		}
	case pkgRule + ".Email":
		t.Format = "email"
	case pkgRule + ".URL", pkgRule + ".URLSchemes":
		t.Format = "uri"
		if r.Key == pkgRule+".URLSchemes" {
			t.AddDescription("Allowed schemes: " + strings.Join(strs(), ", ") + ".")
		}
	case pkgRule + ".UUID", pkgRule + ".UUIDVersion":
		t.Format = "uuid"
	case pkgRule + ".ULID":
		t.Pattern = "^[0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{26}$"
	case pkgRule + ".Date":
		t.Format = "date"
	case pkgRule + ".DateTime":
		t.Format = "date-time"
	case pkgRule + ".IPv4":
		t.Format = "ipv4"
	case pkgRule + ".IPv6":
		t.Format = "ipv6"
	case pkgRule + ".HexColor":
		t.Pattern = "^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$"
	case pkgRule + ".Regex":
		if p := str(0); p != "" {
			t.Pattern = p
		}
	case pkgRule + ".Digits":
		if v, ok := num(0); ok {
			t.Pattern = fmt.Sprintf("^[0-9]{%s}$", formatNum(v))
		}
	case pkgRule + ".MultipleOf":
		if v, ok := num(0); ok {
			t.MultipleOf = &v
		}
	case pkgRule + ".Decimal":
		if v, ok := num(0); ok {
			t.AddDescription(fmt.Sprintf("Has %s decimal places.", formatNum(v)))
		}
	case pkgRule + ".Timezone":
		t.AddDescription("An IANA time zone name, such as America/Chicago.")
	case pkgRule + ".DateFormat":
		if layout := str(0); layout != "" {
			t.AddDescription("Uses the Go time layout " + layout + ".")
		}
	case pkgRule + ".Image":
		t.AddDescription("A JPEG, PNG, GIF, BMP or WebP image.")
	case pkgRule + ".Mimes", pkgRule + ".Extensions":
		t.AddDescription("Allowed types: " + strings.Join(strs(), ", ") + ".")
	case pkgRule + ".Password":
		if t.MinLength == nil {
			t.MinLength = openapi.Int(8)
		}
	case pkgRule + ".After", pkgRule + ".AfterOrEqual", pkgRule + ".Before", pkgRule + ".BeforeOrEqual",
		pkgRule + ".GT", pkgRule + ".GTE", pkgRule + ".LT", pkgRule + ".LTE", pkgRule + ".Same", pkgRule + ".Different":
		if name := other(); name != "" {
			t.AddDescription(comparison[strings.TrimPrefix(r.Key, pkgRule+".")] + " " + name + ".")
		}
	case pkgRule + ".Unique":
		if table, column := str(0), str(1); table != "" {
			t.AddDescription("Must be unique in " + table + "." + column + ".")
		}
	case pkgRule + ".Exists":
		if table, column := str(0), str(1); table != "" {
			t.AddDescription("Must exist in " + table + "." + column + ".")
		}
	case pkgModel + ".Unique":
		if len(r.TypeArgs) > 0 {
			column := str(0)
			if column == "" {
				column = naming.Snake(f.Var.Name())
			}
			t.AddDescription("Must be unique in " + tableName(r.TypeArgs[0]) + "." + column + ".")
		}
	case pkgModel + ".Exists":
		if len(r.TypeArgs) > 0 {
			column := str(0)
			if column == "" {
				column = "id"
			}
			t.AddDescription("Must exist in " + tableName(r.TypeArgs[0]) + "." + column + ".")
		}
	}
}

var comparison = map[string]string{
	"After":         "Must be after",
	"AfterOrEqual":  "Must be on or after",
	"Before":        "Must be before",
	"BeforeOrEqual": "Must be on or before",
	"GT":            "Must be greater than",
	"GTE":           "Must be at least",
	"LT":            "Must be less than",
	"LTE":           "Must be at most",
	"Same":          "Must match",
	"Different":     "Must differ from",
}

// enumArgs returns the constant values passed to In or NotIn, or nil when
// one of them isn't constant, such as a spread slice.
func (g *generator) enumArgs(r fieldRule) []any {
	if r.Call == nil {
		return nil
	}
	args, info := r.Call.Args, r.Info
	if r.Call.Ellipsis.IsValid() {
		args, info = g.sliceElements(r.Info, args[len(args)-1])
		if args == nil {
			return nil
		}
	}
	var values []any
	for _, arg := range args {
		tv, ok := info.Types[arg]
		if !ok || tv.Value == nil {
			return nil
		}
		v := schema.Value(tv.Value)
		if v == nil {
			return nil
		}
		values = append(values, v)
	}

	return values
}

// sliceElements returns the elements of a slice spread into a rule, as in
// rule.In(models.Stages...), when the slice is a package-level variable set
// to a composite literal.
func (g *generator) sliceElements(info *types.Info, e ast.Expr) ([]ast.Expr, *types.Info) {
	var id *ast.Ident
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = e
	case *ast.SelectorExpr:
		id = e.Sel
	case *ast.CompositeLit:
		return e.Elts, info
	default:
		return nil, nil
	}
	v, ok := info.Uses[id].(*types.Var)
	if !ok {
		return nil, nil
	}
	init, ok := g.prog.Vars[v]
	if !ok {
		return nil, nil
	}
	lit, ok := ast.Unparen(init.Expr).(*ast.CompositeLit)
	if !ok {
		return nil, nil
	}

	return lit.Elts, init.Info
}

func (g *generator) jsonName(v *types.Var) string {
	if name, ok := g.jsonNames[v]; ok {
		return name
	}

	return naming.Snake(v.Name())
}

func formatNum(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

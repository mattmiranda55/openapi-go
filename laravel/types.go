package laravel

import (
	"go/types"

	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/schema"
)

const (
	pkgWeb        = "go.laravel.com/web"
	pkgModel      = "go.laravel.com/model"
	pkgRule       = "go.laravel.com/validation/rule"
	pkgValidation = "go.laravel.com/validation"
	pkgAuth       = "go.laravel.com/auth"
	pkgPagination = "go.laravel.com/pagination"
	pkgDB         = "go.laravel.com/db"
)

// laravelTypes describes the Laravel for Go types that write their own JSON.
func laravelTypes(g *schema.Generator, t types.Type) (*openapi.Schema, bool) {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil, false
	}
	arg := func() types.Type { return n.TypeArgs().At(0) }

	switch schema.QualifiedName(n) {
	case pkgValidation + ".Sometimes", pkgDB + ".JSON":
		return g.Schema(arg()), true
	case "go.laravel.com/date.Date":
		return &openapi.Schema{Type: openapi.Types{"string"}, Format: "date"}, true
	case "go.laravel.com/numeric.Decimal":
		return &openapi.Schema{Type: openapi.Types{"string"}, Format: "decimal"}, true
	case pkgWeb + ".Upload":
		return &openapi.Schema{Type: openapi.Types{"string"}, Format: "binary"}, true
	case pkgPagination + ".CursorPaginator":
		return g.Component(schema.Qualified(n), schema.TypeName(arg())+"CursorPage", func() *openapi.Schema {
			return openapi.Object(
				"data", &openapi.Schema{Type: openapi.Types{"array"}, Items: g.Schema(arg())},
				"path", openapi.Type("string"),
				"per_page", openapi.Type("integer"),
				"next_cursor", openapi.Nullable(openapi.Type("string")),
				"next_page_url", openapi.Nullable(openapi.Type("string")),
				"prev_cursor", openapi.Nullable(openapi.Type("string")),
				"prev_page_url", openapi.Nullable(openapi.Type("string")),
			).WithRequired()
		}), true
	case pkgPagination + ".Paginator":
		return g.Component(schema.Qualified(n), schema.TypeName(arg())+"Page", func() *openapi.Schema {
			link := openapi.Object(
				"url", openapi.Nullable(openapi.Type("string")),
				"label", openapi.Type("string"),
				"page", openapi.Nullable(openapi.Type("integer")),
				"active", openapi.Type("boolean"),
			)
			link.Required = []string{"url", "label", "active"}
			return openapi.Object(
				"current_page", openapi.Type("integer"),
				"data", &openapi.Schema{Type: openapi.Types{"array"}, Items: g.Schema(arg())},
				"first_page_url", openapi.Type("string"),
				"from", openapi.Nullable(openapi.Type("integer")),
				"last_page", openapi.Type("integer"),
				"last_page_url", openapi.Type("string"),
				"links", &openapi.Schema{Type: openapi.Types{"array"}, Items: link},
				"next_page_url", openapi.Nullable(openapi.Type("string")),
				"path", openapi.Type("string"),
				"per_page", openapi.Type("integer"),
				"prev_page_url", openapi.Nullable(openapi.Type("string")),
				"to", openapi.Nullable(openapi.Type("integer")),
				"total", openapi.Type("integer"),
			).WithRequired()
		}), true
	case pkgPagination + ".SimplePaginator":
		return g.Component(schema.Qualified(n), schema.TypeName(arg())+"SimplePage", func() *openapi.Schema {
			return openapi.Object(
				"current_page", openapi.Type("integer"),
				"current_page_url", openapi.Type("string"),
				"data", &openapi.Schema{Type: openapi.Types{"array"}, Items: g.Schema(arg())},
				"first_page_url", openapi.Type("string"),
				"from", openapi.Nullable(openapi.Type("integer")),
				"next_page_url", openapi.Nullable(openapi.Type("string")),
				"path", openapi.Type("string"),
				"per_page", openapi.Type("integer"),
				"prev_page_url", openapi.Nullable(openapi.Type("string")),
				"to", openapi.Nullable(openapi.Type("integer")),
			).WithRequired()
		}), true
	}

	return nil, false
}

// subst replaces the type parameters in t with the arguments of a generic
// call, so a helper like Item[T] that returns web.JSON(envelope[T]{...})
// describes envelope[Company] when called with a Company.
func subst(t types.Type, params *types.TypeParamList, args []types.Type) types.Type {
	if params == nil || params.Len() == 0 || len(args) == 0 {
		return t
	}
	var walk func(t types.Type) types.Type
	walk = func(t types.Type) types.Type {
		switch t := t.(type) {
		case *types.TypeParam:
			for i := range params.Len() {
				if params.At(i).Obj() == t.Obj() && i < len(args) {
					return args[i]
				}
			}
			return t
		case *types.Pointer:
			return types.NewPointer(walk(t.Elem()))
		case *types.Slice:
			return types.NewSlice(walk(t.Elem()))
		case *types.Array:
			return types.NewArray(walk(t.Elem()), t.Len())
		case *types.Map:
			return types.NewMap(walk(t.Key()), walk(t.Elem()))
		case *types.Named:
			targs := t.TypeArgs()
			if targs == nil || targs.Len() == 0 {
				return t
			}
			replaced := make([]types.Type, targs.Len())
			for i := range targs.Len() {
				replaced[i] = walk(targs.At(i))
			}
			inst, err := types.Instantiate(nil, t.Origin(), replaced, false)
			if err != nil {
				return t
			}
			return inst
		}
		return t
	}

	return walk(t)
}

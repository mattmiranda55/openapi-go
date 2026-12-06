package laravel

import (
	"go/types"
	"strings"

	"github.com/mattmiranda55/openapi-go/internal/naming"
)

// names derives an operation's ID, summary and tag from its route name, such
// as "api.contacts.index", or from its handler, "app/handlers/contacts.Index".
type names struct {
	ID      string
	Summary string
	Tag     string
}

func nameRoute(routeName, handler, uri string) names {
	var segments []string
	if routeName != "" {
		segments = strings.Split(routeName, ".")
	} else {
		pkg, fn := splitHandler(handler)
		segments = []string{pkg, naming.Snake(fn)}
	}

	action := segments[len(segments)-1]
	resource := ""
	if len(segments) > 1 {
		resource = segments[len(segments)-2]
	}
	parent := ""
	if len(segments) > 2 {
		candidate := segments[len(segments)-3]
		if strings.Contains(uri, "{"+naming.Singular(strings.ReplaceAll(candidate, "-", "_"))+"}") {
			parent = candidate
		}
	}

	plural := naming.Words(resource)
	single := naming.Singular(plural)
	if parent != "" {
		prefix := naming.Singular(naming.Words(parent))
		plural, single = prefix+" "+plural, prefix+" "+single
	}

	var summary string
	switch action {
	case "index":
		summary = "List " + plural
	case "show":
		summary = "Show " + single
	case "store":
		summary = "Create " + single
	case "update":
		summary = "Update " + single
	case "destroy":
		summary = "Delete " + single
	default:
		verb := naming.Words(action)
		noun := plural
		if strings.Contains(uri, "{"+strings.ReplaceAll(naming.Singular(resource), "-", "_")+"}") {
			noun = single
		}
		if resource == "" {
			summary = naming.UpperFirst(verb)
		} else if strings.Contains(verb, " ") {
			summary = naming.UpperFirst(noun + " " + verb)
		} else {
			summary = naming.UpperFirst(verb + " " + noun)
		}
	}

	id := routeName
	if id == "" {
		id = strings.Join(segments, ".")
	}
	tag := resource
	if tag == "" {
		tag = action
	}

	return names{ID: id, Summary: naming.UpperFirst(strings.TrimSpace(summary)), Tag: naming.Title(naming.Words(tag))}
}

func splitHandler(handler string) (pkg, fn string) {
	slash := strings.LastIndex(handler, "/")
	rest := handler[slash+1:]
	pkg, fn, _ = strings.Cut(rest, ".")

	return pkg, fn
}

// tableName guesses a model's table the way Laravel names it: the plural of
// the type's name in snake case.
func tableName(t types.Type) string {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return ""
	}

	return naming.Plural(naming.Snake(n.Obj().Name()))
}

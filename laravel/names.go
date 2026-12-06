package laravel

import (
	"go/types"
	"strings"
	"unicode"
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
		segments = []string{pkg, snake(fn)}
	}

	action := segments[len(segments)-1]
	resource := ""
	if len(segments) > 1 {
		resource = segments[len(segments)-2]
	}
	parent := ""
	if len(segments) > 2 {
		candidate := segments[len(segments)-3]
		if strings.Contains(uri, "{"+singular(strings.ReplaceAll(candidate, "-", "_"))+"}") {
			parent = candidate
		}
	}

	plural := words(resource)
	single := singular(plural)
	if parent != "" {
		prefix := singular(words(parent))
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
		verb := words(action)
		noun := plural
		if strings.Contains(uri, "{"+strings.ReplaceAll(singular(resource), "-", "_")+"}") {
			noun = single
		}
		if resource == "" {
			summary = upperFirst(verb)
		} else if strings.Contains(verb, " ") {
			summary = upperFirst(noun + " " + verb)
		} else {
			summary = upperFirst(verb + " " + noun)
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

	return names{ID: id, Summary: upperFirst(strings.TrimSpace(summary)), Tag: title(words(tag))}
}

func splitHandler(handler string) (pkg, fn string) {
	slash := strings.LastIndex(handler, "/")
	rest := handler[slash+1:]
	pkg, fn, _ = strings.Cut(rest, ".")

	return pkg, fn
}

// words turns "custom-fields" or "custom_fields" into "custom fields".
func words(s string) string {
	return strings.NewReplacer("-", " ", "_", " ").Replace(s)
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}

func title(s string) string {
	parts := strings.Fields(s)
	for i, p := range parts {
		parts[i] = upperFirst(p)
	}

	return strings.Join(parts, " ")
}

// singular turns the last word of an English plural into its singular, for
// the usual resource names: "companies", "addresses", "contacts".
func singular(s string) string {
	head, last := "", s
	if i := strings.LastIndexAny(s, " _"); i >= 0 {
		head, last = s[:i+1], s[i+1:]
	}
	switch {
	case strings.HasSuffix(last, "ies") && len(last) > 3:
		last = last[:len(last)-3] + "y"
	case strings.HasSuffix(last, "sses"), strings.HasSuffix(last, "xes"),
		strings.HasSuffix(last, "ches"), strings.HasSuffix(last, "shes"):
		last = last[:len(last)-2]
	case strings.HasSuffix(last, "ss"), strings.HasSuffix(last, "us"):
	case strings.HasSuffix(last, "s") && len(last) > 1:
		last = last[:len(last)-1]
	}

	return head + last
}

// plural is the reverse of singular for the same simple cases.
func plural(s string) string {
	switch {
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}

	return s + "s"
}

// snake turns a Go name into snake case: "UserID" is "user_id",
// "APIToken" is "api_token".
func snake(s string) string {
	r := []rune(s)
	var b strings.Builder
	for i, c := range r {
		if unicode.IsUpper(c) {
			if i > 0 && (unicode.IsLower(r[i-1]) || (i+1 < len(r) && unicode.IsLower(r[i+1]) && unicode.IsUpper(r[i-1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(c))
			continue
		}
		b.WriteRune(c)
	}

	return b.String()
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

	return plural(snake(n.Obj().Name()))
}

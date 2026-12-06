// Package naming turns identifiers and path segments into the words that
// operation summaries and tags use.
package naming

import (
	"strings"
	"unicode"
)

// Words turns "custom-fields" or "custom_fields" into "custom fields".
func Words(s string) string {
	return strings.NewReplacer("-", " ", "_", " ").Replace(s)
}

func UpperFirst(s string) string {
	if s == "" {
		return s
	}

	return strings.ToUpper(s[:1]) + s[1:]
}

func Title(s string) string {
	parts := strings.Fields(s)
	for i, p := range parts {
		parts[i] = UpperFirst(p)
	}

	return strings.Join(parts, " ")
}

// Singular turns the last word of an English plural into its singular, for
// the usual resource names: "companies", "addresses", "contacts".
func Singular(s string) string {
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

// Plural is the reverse of Singular for the same simple cases.
func Plural(s string) string {
	switch {
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}

	return s + "s"
}

// Snake turns a Go name into snake case: "UserID" is "user_id",
// "APIToken" is "api_token".
func Snake(s string) string {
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

// Package adapter holds the settings every framework adapter shares.
package adapter

import "strings"

// Middleware describes what a middleware adds to the operations it wraps. It's
// keyed in config by the middleware's qualified name, such as
// "app/middleware.Authenticate", where "*" matches any text.
type Middleware struct {
	// Responses are the error statuses the middleware may answer with, such
	// as 401 for authentication or 429 for a rate limit.
	Responses []int `json:"responses"`
	// Security names a scheme in the document's security schemes that the
	// middleware enforces.
	Security string `json:"security"`
	// Scopes reads the middleware's string arguments in the source, such as
	// RequireScope("posts:write"), as the scopes its security requirement
	// lists.
	Scopes bool `json:"scopes"`
}

// Match reports whether text matches pattern, where "*" matches any run of
// characters, slashes included.
func Match(pattern, text string) bool {
	parts := strings.Split(pattern, "*")
	if len(parts) == 1 {
		return pattern == text
	}
	if !strings.HasPrefix(text, parts[0]) {
		return false
	}
	text = text[len(parts[0]):]
	for _, part := range parts[1 : len(parts)-1] {
		i := strings.Index(text, part)
		if i < 0 {
			return false
		}
		text = text[i+len(part):]
	}

	return strings.HasSuffix(text, parts[len(parts)-1])
}

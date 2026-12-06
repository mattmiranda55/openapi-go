package middleware

import (
	"net/http"
	"slices"

	"go.laravel.com/web"
)

type Authenticate struct{}

func (Authenticate) Handle(r *web.Request, next web.Next) *web.Response {
	if r.BearerToken() == "" {
		return web.Abort(http.StatusUnauthorized)
	}

	return next(r)
}

type RequireScope struct {
	Scopes []string
}

func Scope(scopes ...string) RequireScope {
	return RequireScope{Scopes: scopes}
}

func (m RequireScope) Handle(r *web.Request, next web.Next) *web.Response {
	granted := []string{}
	for _, scope := range m.Scopes {
		if !slices.Contains(granted, scope) {
			return web.Abort(http.StatusForbidden)
		}
	}

	return next(r)
}

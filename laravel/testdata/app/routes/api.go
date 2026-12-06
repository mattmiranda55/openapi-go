package routes

import (
	"go.laravel.com/config"
	laramw "go.laravel.com/middleware"
	"go.laravel.com/routing"

	"app/handlers/companies"
	"app/handlers/contacts"
	"app/handlers/me"
	"app/middleware"
	apidocs "app/resources/api"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Handle("GET /openapi.json", apidocs.Handler())
	route.Handle("GET /docs/{file}", apidocs.Handler())

	authed := route.Middleware(middleware.Authenticate{}, laramw.ThrottlePerMinute(120))

	authed.Get("/me", me.Show).Name("me.show")

	authed.Middleware(middleware.Scope("contacts:read")).Group(func(route *routing.Router) {
		route.Get("/contacts", contacts.Index).Name("contacts.index")
		route.Get("/contacts/{contact}", contacts.Show).Name("contacts.show")
		route.Get("/contacts/by-slug/{contact:slug}", contacts.BySlug).Name("contacts.by-slug")
	})

	write := authed.Middleware(middleware.Scope("contacts:read", "contacts:write"))
	write.Post("/contacts", contacts.Store).Name("contacts.store")
	write.Patch("/contacts/{contact}", contacts.Update).Name("contacts.update")
	write.Delete("/contacts/{contact}", contacts.Destroy).Name("contacts.destroy")
	write.Post("/contacts/{contact}/archive", contacts.Archive).Name("contacts.archive")

	authed.Resource("companies", routing.Resource{
		Index:   companies.Index,
		Store:   companies.Store,
		Show:    companies.Show,
		Update:  companies.Update,
		Destroy: companies.Destroy,
	})
}

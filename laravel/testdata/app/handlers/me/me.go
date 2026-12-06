package me

import (
	"go.laravel.com/web"

	"app/models"
	"app/support/api"
)

func Show(r *web.Request) *web.Response {
	return api.Item(r.User[models.User]())
}

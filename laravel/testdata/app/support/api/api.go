package api

import (
	"go.laravel.com/pagination"
	"go.laravel.com/web"
)

func Item(v any) *web.Response {
	return web.JSON(map[string]any{"data": v})
}

func Created(v any) *web.Response {
	return web.Created(map[string]any{"data": v})
}

func List[T any](p *pagination.CursorPaginator[T]) *web.Response {
	return web.JSON(p.WithQueryString())
}

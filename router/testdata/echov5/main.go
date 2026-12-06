package main

import (
	"net/http"

	"github.com/labstack/echo/v5"
)

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Post struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

type CreateUserRequest struct {
	Name  string `json:"name" validate:"required,min=2,max=100"`
	Email string `json:"email" validate:"required,email"`
}

type ListUsersParams struct {
	Page int    `query:"page" validate:"omitempty,min=1"`
	Sort string `query:"sort" validate:"omitempty,oneof=name created_at"`
}

type Handlers struct{}

func (h *Handlers) List(c *echo.Context) error {
	var p ListUsersParams
	if err := echo.BindQueryParams(c, &p); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, []User{})
}

func (h *Handlers) Create(c *echo.Context) error {
	var req CreateUserRequest
	if err := echo.BindBody(c, &req); err != nil {
		return err
	}
	return c.JSON(http.StatusCreated, User{Name: req.Name, Email: req.Email})
}

func (h *Handlers) Show(c *echo.Context) error {
	id, err := echo.PathParam[int64](c, "id")
	if err != nil {
		return echo.ErrBadRequest
	}
	if id == 0 {
		return echo.NewHTTPError(http.StatusNotFound, "user not found")
	}
	return c.JSON(http.StatusOK, User{ID: id})
}

func (h *Handlers) Destroy(c *echo.Context) error {
	return c.NoContent(http.StatusNoContent)
}

// Posts lists a user's posts, newest first.
func (h *Handlers) Posts(c *echo.Context) error {
	limit, err := echo.QueryParamOr(c, "limit", 20)
	if err != nil {
		return echo.ErrBadRequest
	}
	return c.JSON(http.StatusOK, map[string]any{"data": []Post{}, "limit": limit})
}

func health(c *echo.Context) error {
	return c.String(http.StatusOK, "ok")
}

func auth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c *echo.Context) error {
		return next(c)
	}
}

func main() {
	e := echo.New()
	e.GET("/health", health)

	h := &Handlers{}
	v1 := e.Group("/api/v1")
	v1.GET("/users", h.List)
	v1.POST("/users", h.Create, auth)
	v1.GET("/users/:id", h.Show)
	v1.DELETE("/users/:id", h.Destroy, auth)
	v1.GET("/users/:id/posts", h.Posts)

	if err := e.Start(":8080"); err != nil {
		e.Logger.Error("server stopped", "error", err)
	}
}

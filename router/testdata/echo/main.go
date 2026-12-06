package main

import (
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
)

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Age   int    `json:"age,omitempty"`
}

type Post struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
}

type CreateUserRequest struct {
	Name  string   `json:"name" validate:"required,min=2,max=100"`
	Email string   `json:"email" validate:"required,email"`
	Age   int      `json:"age" validate:"omitempty,gte=13,lte=130"`
	Tags  []string `json:"tags" validate:"omitempty,max=5,dive,min=1,max=20"`
}

type UpdateUserRequest struct {
	ID   int64  `param:"id"`
	Name string `json:"name" validate:"omitempty,min=2"`
}

type ListUsersParams struct {
	Page int    `query:"page" validate:"omitempty,min=1"`
	Sort string `query:"sort" validate:"omitempty,oneof=name created_at"`
}

func listUsers(c echo.Context) error {
	var p ListUsersParams
	if err := c.Bind(&p); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, map[string]any{"data": []User{}, "page": p.Page})
}

func createUser(c echo.Context) error {
	var req CreateUserRequest
	if err := c.Bind(&req); err != nil {
		return err
	}
	if err := c.Validate(&req); err != nil {
		return echo.NewHTTPError(http.StatusUnprocessableEntity, err.Error())
	}
	return c.JSON(http.StatusCreated, User{Name: req.Name, Email: req.Email})
}

// getUser returns one user by ID.
func getUser(c echo.Context) error {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		return echo.ErrBadRequest
	}
	if id == 0 {
		return echo.ErrNotFound
	}
	return c.JSON(http.StatusOK, User{ID: id})
}

func updateUser(c echo.Context) error {
	var req UpdateUserRequest
	if err := c.Bind(&req); err != nil {
		return err
	}
	return c.JSON(http.StatusOK, User{ID: req.ID, Name: req.Name})
}

func deleteUser(c echo.Context) error {
	return c.NoContent(http.StatusNoContent)
}

func createPost(c echo.Context) error {
	title := c.FormValue("title")
	if _, err := c.FormFile("cover"); err != nil {
		return echo.NewHTTPError(http.StatusBadRequest, "cover is required")
	}
	return c.JSON(http.StatusCreated, Post{Title: title})
}

func health(c echo.Context) error {
	return c.String(http.StatusOK, "ok")
}

func auth(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if c.Request().Header.Get("Authorization") == "" {
			return echo.ErrUnauthorized
		}
		return next(c)
	}
}

func requireScope(scope string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc { return next }
}

func main() {
	e := echo.New()
	e.Use(middleware.Recover())
	e.GET("/health", health)

	api := e.Group("/api/v1")
	users := api.Group("/users")
	users.GET("", listUsers)
	users.POST("", createUser, auth)
	users.GET("/:id", getUser)
	users.PUT("/:id", updateUser, auth)
	users.DELETE("/:id", deleteUser, auth)

	posts := api.Group("/posts", auth)
	posts.POST("", createPost, requireScope("posts:write"))

	e.Logger.Fatal(e.Start(":8080"))
}

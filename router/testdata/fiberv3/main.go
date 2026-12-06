package main

import (
	"github.com/gofiber/fiber/v3"
)

type User struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type CreateUserRequest struct {
	Name  string `json:"name" validate:"required,min=2,max=100"`
	Email string `json:"email" validate:"required,email"`
}

type ListUsersQuery struct {
	Page   int    `query:"page" validate:"omitempty,min=1"`
	Search string `query:"q"`
}

type UserParams struct {
	ID int `uri:"id" validate:"required,min=1"`
}

func listUsers(c fiber.Ctx) error {
	var q ListUsersQuery
	if err := c.Bind().Query(&q); err != nil {
		return fiber.ErrBadRequest
	}
	return c.JSON(fiber.Map{"data": []User{}, "page": q.Page})
}

func createUser(c fiber.Ctx) error {
	var req CreateUserRequest
	if err := c.Bind().Body(&req); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return c.Status(fiber.StatusCreated).JSON(User{Name: req.Name, Email: req.Email})
}

func getUser(c fiber.Ctx) error {
	var p UserParams
	if err := c.Bind().URI(&p); err != nil {
		return fiber.ErrBadRequest
	}
	return c.JSON(User{ID: p.ID})
}

func deleteUser(c fiber.Ctx) error {
	id := fiber.Params[int](c, "id")
	if id == 0 {
		return fiber.ErrNotFound
	}
	return c.SendStatus(fiber.StatusNoContent)
}

func health(c fiber.Ctx) error {
	return c.SendString("ok")
}

func auth(c fiber.Ctx) error {
	return c.Next()
}

func main() {
	app := fiber.New()
	app.Get("/health", health)

	api := app.Group("/api/v1")
	api.Get("/users", listUsers)
	api.Post("/users", auth, createUser)
	api.Get("/users/:id", getUser)
	api.Delete("/users/:id", auth, deleteUser)

	app.Listen(":8080")
}

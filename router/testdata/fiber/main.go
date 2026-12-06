package main

import (
	"github.com/gofiber/fiber/v2"
)

type User struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type Post struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type CreateUserRequest struct {
	Name  string `json:"name" validate:"required,min=2,max=100"`
	Email string `json:"email" validate:"required,email"`
}

type ListUsersQuery struct {
	Page   int    `query:"page" validate:"omitempty,min=1"`
	Search string `query:"q"`
}

func listUsers(c *fiber.Ctx) error {
	var q ListUsersQuery
	if err := c.QueryParser(&q); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, err.Error())
	}
	return c.JSON(fiber.Map{"data": []User{}, "page": q.Page})
}

func createUser(c *fiber.Ctx) error {
	var req CreateUserRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}
	return c.Status(fiber.StatusCreated).JSON(User{Name: req.Name, Email: req.Email})
}

func getUser(c *fiber.Ctx) error {
	id, err := c.ParamsInt("id")
	if err != nil {
		return fiber.ErrBadRequest
	}
	if id == 0 {
		return fiber.ErrNotFound
	}
	return c.JSON(User{ID: id})
}

func updateUser(c *fiber.Ctx) error {
	var req CreateUserRequest
	if err := c.BodyParser(&req); err != nil {
		return fiber.ErrBadRequest
	}
	return c.JSON(User{Name: req.Name})
}

func deleteUser(c *fiber.Ctx) error {
	return c.SendStatus(fiber.StatusNoContent)
}

func createPost(c *fiber.Ctx) error {
	title := c.FormValue("title")
	if _, err := c.FormFile("cover"); err != nil {
		return fiber.NewError(fiber.StatusBadRequest, "cover is required")
	}
	c.Status(fiber.StatusCreated)
	return c.JSON(Post{Title: title})
}

func health(c *fiber.Ctx) error {
	return c.SendString("ok")
}

func auth(c *fiber.Ctx) error {
	if c.Get("Authorization") == "" {
		return fiber.ErrUnauthorized
	}
	return c.Next()
}

func requireScope(scope string) fiber.Handler {
	return func(c *fiber.Ctx) error { return c.Next() }
}

func main() {
	app := fiber.New()
	app.Get("/health", health)

	api := app.Group("/api/v1")
	users := api.Group("/users")
	users.Get("/", listUsers)
	users.Post("/", auth, createUser)
	users.Get("/:id<int>", getUser)
	users.Patch("/:id", auth, updateUser)
	users.Delete("/:id", auth, deleteUser)

	api.Route("/posts", func(r fiber.Router) {
		r.Post("/", auth, requireScope("posts:write"), createPost)
	})

	app.Listen(":8080")
}

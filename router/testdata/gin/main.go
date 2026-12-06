package main

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role,omitempty"`
}

type Post struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
}

// CreateUserRequest is the body for creating a user.
type CreateUserRequest struct {
	Name  string `json:"name" binding:"required,min=2,max=100"`
	Email string `json:"email" binding:"required,email"`
	// Role defaults to member.
	Role string `json:"role" binding:"omitempty,oneof=admin member"`
}

type UpdateUserRequest struct {
	Name *string `json:"name" binding:"omitempty,min=2"`
}

type ListUsersQuery struct {
	Page    int    `form:"page" binding:"omitempty,min=1"`
	PerPage int    `form:"per_page" binding:"omitempty,min=1,max=100"`
	Search  string `form:"q"`
}

type UserURI struct {
	ID int64 `uri:"id" binding:"required"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

type UserHandler struct {
	users map[int64]User
}

func (h *UserHandler) List(c *gin.Context) {
	var q ListUsersQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		badRequest(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"data": []User{}, "page": q.Page})
}

// Create adds a user.
//
// The email must not belong to another user.
func (h *UserHandler) Create(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequest(c, err)
		return
	}
	c.JSON(http.StatusCreated, User{Name: req.Name, Email: req.Email, Role: req.Role})
}

func (h *UserHandler) Show(c *gin.Context) {
	var uri UserURI
	if err := c.ShouldBindUri(&uri); err != nil {
		badRequest(c, err)
		return
	}
	u, ok := h.users[uri.ID]
	if !ok {
		c.JSON(http.StatusNotFound, ErrorResponse{Error: "user not found"})
		return
	}
	c.JSON(http.StatusOK, u)
}

func (h *UserHandler) Update(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		badRequest(c, err)
		return
	}
	var req UpdateUserRequest
	if err := c.BindJSON(&req); err != nil {
		return
	}
	c.JSON(http.StatusOK, h.users[id])
}

func (h *UserHandler) Delete(c *gin.Context) {
	delete(h.users, 0)
	c.Status(http.StatusNoContent)
}

func listUserPosts(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	c.JSON(http.StatusOK, gin.H{"data": []Post{}, "limit": limit})
}

func createPost(posts []Post) gin.HandlerFunc {
	return func(c *gin.Context) {
		title := c.PostForm("title")
		if _, err := c.FormFile("cover"); err != nil {
			badRequest(c, err)
			return
		}
		c.JSON(http.StatusCreated, Post{Title: title})
	}
}

func health(c *gin.Context) {
	c.String(http.StatusOK, "ok")
}

func badRequest(c *gin.Context, err error) {
	c.AbortWithStatusJSON(http.StatusBadRequest, ErrorResponse{Error: err.Error()})
}

func auth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetHeader("Authorization") == "" {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		c.Next()
	}
}

func requireScope(scope string) gin.HandlerFunc {
	return func(c *gin.Context) { c.Next() }
}

func main() {
	r := gin.Default()
	r.GET("/health", health)
	routes(r)
	r.Run()
}

func routes(r *gin.Engine) {
	h := &UserHandler{users: map[int64]User{}}
	api := r.Group("/api/v1")
	users := api.Group("/users")
	users.GET("", h.List)
	users.POST("", auth(), h.Create)
	users.GET("/:id", h.Show)
	users.PATCH("/:id", auth(), h.Update)
	users.DELETE("/:id", auth(), h.Delete)
	users.GET("/:id/posts", listUserPosts)

	posts := api.Group("/posts", auth())
	posts.POST("", requireScope("posts:write"), createPost(nil))
}

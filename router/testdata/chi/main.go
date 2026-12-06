package main

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/render"

	apidocs "app/api"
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

type APIError struct {
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, APIError{Message: message})
}

func listUsers(w http.ResponseWriter, r *http.Request) {
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "page must be a number")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": []User{}, "page": page})
}

func createUser(w http.ResponseWriter, r *http.Request) {
	var req CreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, User{Name: req.Name, Email: req.Email})
}

func getUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "0" {
		http.Error(w, "user not found", http.StatusNotFound)
		return
	}
	render.JSON(w, r, User{})
}

func updateUser(w http.ResponseWriter, r *http.Request) {
	var req CreateUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, User{Name: req.Name})
}

func deleteUser(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// createPost publishes a post for the signed in user.
func createPost(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Idempotency-Key") == "" {
		writeError(w, http.StatusBadRequest, "Idempotency-Key is required")
		return
	}
	render.Status(r, http.StatusCreated)
	render.JSON(w, r, Post{})
}

func health(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("ok"))
}

func auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func requireScope(scope string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler { return next }
}

func usersRouter() chi.Router {
	r := chi.NewRouter()
	r.Get("/", listUsers)
	r.Get("/{id:[0-9]+}", getUser)
	r.Group(func(r chi.Router) {
		r.Use(auth)
		r.Post("/", createUser)
		r.Put("/{id}", updateUser)
		r.Delete("/{id}", deleteUser)
	})
	return r
}

func main() {
	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Get("/health", health)
	r.Method(http.MethodGet, "/openapi.json", apidocs.Handler())
	r.Method(http.MethodGet, "/docs/{file}", apidocs.Handler())
	r.Route("/api/v1", func(r chi.Router) {
		r.Mount("/users", usersRouter())
		r.With(auth, requireScope("posts:write")).Post("/posts", createPost)
	})
	http.ListenAndServe(":8080", r)
}

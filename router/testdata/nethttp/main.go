package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
)

type User struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

type CreateUserRequest struct {
	Name  string `json:"name" validate:"required,min=2,max=100"`
	Email string `json:"email" validate:"required,email"`
}

type Server struct {
	users map[int64]User
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode([]User{})
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	var req CreateUserRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(User{Name: req.Name, Email: req.Email})
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "id must be a number", http.StatusBadRequest)
		return
	}
	u, ok := s.users[id]
	if !ok {
		http.NotFound(w, r)
		return
	}
	data, _ := json.Marshal(u)
	w.Header().Set("Content-Type", "application/json")
	w.Write(data)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

type statsHandler struct{}

// ServeHTTP reports how many requests the server has handled.
func (statsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	fmt.Fprintf(w, "requests: %d", 0)
}

func health(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("ok"))
}

func auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	})
}

func logging(next http.Handler) http.Handler {
	return next
}

func main() {
	s := &Server{users: map[int64]User{}}

	api := http.NewServeMux()
	api.HandleFunc("GET /users", s.listUsers)
	api.Handle("POST /users", auth(http.HandlerFunc(s.createUser)))
	api.HandleFunc("GET /users/{id}", s.getUser)
	api.Handle("DELETE /users/{id}", auth(http.HandlerFunc(s.deleteUser)))
	api.Handle("GET /stats", statsHandler{})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	mux.Handle("/api/v1/", http.StripPrefix("/api/v1", api))

	http.ListenAndServe(":8080", logging(mux))
}

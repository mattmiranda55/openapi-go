// Command openapi-go writes an OpenAPI document for a Laravel for Go app.
//
//	laravel route:list --json --middleware > routes.json
//	openapi-go -dir . -routes routes.json -config openapi.config.json -o openapi.json
//
// The config file holds laravel.Config's fields as JSON, apart from Dir,
// Routes and Warn.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"go.laravel.com/web"

	"github.com/mattmiranda55/openapi-go/laravel"
)

// listedRoute is one route as `laravel route:list --json` prints it.
type listedRoute struct {
	Domain     string   `json:"domain"`
	Methods    []string `json:"methods"`
	URI        string   `json:"uri"`
	Name       string   `json:"name"`
	Handler    string   `json:"handler"`
	Middleware []string `json:"middleware"`
}

func main() {
	dir := flag.String("dir", ".", "the app's module root")
	routesPath := flag.String("routes", "", "the output of `laravel route:list --json --middleware`")
	configPath := flag.String("config", "", "a JSON file with the generator's settings")
	out := flag.String("o", "", "where to write the document; stdout when empty")
	flag.Parse()

	if err := run(*dir, *routesPath, *configPath, *out); err != nil {
		fmt.Fprintln(os.Stderr, "openapi-go:", err)
		os.Exit(1)
	}
}

func run(dir, routesPath, configPath, out string) error {
	if routesPath == "" || configPath == "" {
		return fmt.Errorf("-routes and -config are required")
	}

	var cfg laravel.Config
	if err := readJSON(configPath, &cfg); err != nil {
		return err
	}
	var listed []listedRoute
	if err := readJSON(routesPath, &listed); err != nil {
		return err
	}
	for _, r := range listed {
		cfg.Routes = append(cfg.Routes, web.Route{
			Name:       r.Name,
			URI:        r.URI,
			Domain:     r.Domain,
			Methods:    r.Methods,
			Handler:    r.Handler,
			Middleware: r.Middleware,
		})
	}
	cfg.Dir = dir
	cfg.Warn = func(message string) { fmt.Fprintln(os.Stderr, "warning:", message) }

	doc, err := laravel.Generate(context.Background(), cfg)
	if err != nil {
		return err
	}
	data, err := doc.JSON()
	if err != nil {
		return err
	}
	if out == "" {
		_, err = os.Stdout.Write(data)
		return err
	}

	return os.WriteFile(out, data, 0o644)
}

func readJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}

	return nil
}

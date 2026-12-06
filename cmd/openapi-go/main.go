// Command openapi-go writes an OpenAPI document for a Laravel for Go app.
//
//	laravel route:list --json --middleware > routes.json
//	openapi-go -dir . -routes routes.json -config openapi.config.json -o openapi.json -docs docs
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
	"path/filepath"

	"go.laravel.com/web"

	"github.com/mattmiranda55/openapi-go/laravel"
	"github.com/mattmiranda55/openapi-go/markdown"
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
	docs := flag.String("docs", "", "a directory to write llms.txt, llms-full.txt and the Markdown pages to")
	docsURL := flag.String("docs-url", "", "the URL the docs directory is served at, for links in llms.txt")
	specURL := flag.String("spec-url", "", "the document's URL or file name, for the link in llms.txt; openapi.json when empty")
	flag.Parse()

	opts := markdown.Options{BaseURL: *docsURL, Spec: *specURL}
	if err := run(*dir, *routesPath, *configPath, *out, *docs, opts); err != nil {
		fmt.Fprintln(os.Stderr, "openapi-go:", err)
		os.Exit(1)
	}
}

func run(dir, routesPath, configPath, out, docs string, opts markdown.Options) error {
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
		if _, err := os.Stdout.Write(data); err != nil {
			return err
		}
	} else if err := os.WriteFile(out, data, 0o644); err != nil {
		return err
	}

	if docs == "" {
		return nil
	}
	files, err := markdown.Render(doc, opts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(docs, 0o755); err != nil {
		return err
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(docs, name), content, 0o644); err != nil {
			return err
		}
	}

	return nil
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

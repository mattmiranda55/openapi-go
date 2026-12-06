// Package project generates every file an application's API docs need from
// one config file: the OpenAPI document, the Markdown docs and llms.txt, and a
// Go package that embeds them and serves them as an http.Handler.
package project

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"

	"github.com/mattmiranda55/openapi-go/adapter"
	"github.com/mattmiranda55/openapi-go/laravel"
	"github.com/mattmiranda55/openapi-go/markdown"
	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/router"
)

// ConfigFile is the config's name in the application's module root.
const ConfigFile = "openapi.config.json"

type Config struct {
	// Framework names the adapter that reads the application: "gin",
	// "echo", "fiber", "chi", "net/http" or "laravel".
	Framework string `json:"framework"`
	// Output is the directory, relative to the module root, that the files
	// are written to. It becomes a Go package.
	Output string `json:"output"`
	// Package is the generated Go package's name. It's the last element of
	// Output when empty.
	Package string `json:"package"`

	Info            openapi.Info                       `json:"info"`
	Servers         []openapi.Server                   `json:"servers"`
	SecuritySchemes map[string]*openapi.SecurityScheme `json:"securitySchemes"`
	// Include keeps only routes whose URI matches one of these patterns,
	// where "*" matches any text.
	Include []string `json:"include"`
	// Exclude drops routes whose URI matches one of these patterns.
	Exclude []string `json:"exclude"`
	// Patterns are the package patterns to load, "./..." when empty.
	Patterns []string `json:"patterns"`
	// Middleware describes what each middleware adds to the operations it
	// wraps, keyed by its qualified name.
	Middleware map[string]adapter.Middleware `json:"middleware"`
	// ValidateTag is the struct tag holding validation rules, for the
	// adapters other than laravel. It's "binding" for gin and "validate"
	// for the others when empty.
	ValidateTag string `json:"validateTag"`

	Docs    markdown.Options `json:"docs"`
	Laravel *Laravel         `json:"laravel"`
}

type Laravel struct {
	// Bootstrap is the import path of the package whose Options function
	// builds the application. It's "<module>/bootstrap" when empty.
	Bootstrap string                   `json:"bootstrap"`
	Responses []laravel.ResponseHelper `json:"responses"`
}

// Load reads the config at path and rejects fields it doesn't know.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	cfg := &Config{}
	if err := dec.Decode(cfg); err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	if cfg.Output == "" {
		return nil, fmt.Errorf("%s: output is required", path)
	}
	if filepath.IsAbs(cfg.Output) || strings.HasPrefix(filepath.Clean(cfg.Output), "..") {
		return nil, fmt.Errorf("%s: output must be a directory inside the module", path)
	}
	switch cfg.Framework {
	case "laravel":
		if cfg.Laravel == nil {
			cfg.Laravel = &Laravel{}
		}
	case "gin", "echo", "fiber", "chi", "net/http":
		if cfg.Laravel != nil {
			return nil, fmt.Errorf("%s: the laravel section only applies to framework laravel", path)
		}
	case "":
		return nil, fmt.Errorf("%s: framework is required", path)
	default:
		return nil, fmt.Errorf("%s: unknown framework %q", path, cfg.Framework)
	}
	if cfg.Package == "" {
		cfg.Package = strings.ReplaceAll(filepath.Base(cfg.Output), "-", "")
	}

	return cfg, nil
}

// Generate builds the files for the application whose module root is root.
// The result is keyed by slash-separated paths relative to cfg.Output.
func Generate(ctx context.Context, root string, cfg *Config, warn func(string)) (map[string][]byte, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	doc, err := document(ctx, root, cfg, warn)
	if err != nil {
		return nil, err
	}

	spec, err := doc.JSON()
	if err != nil {
		return nil, err
	}
	docs, err := markdown.Render(doc, cfg.Docs)
	if err != nil {
		return nil, err
	}

	files := map[string][]byte{
		"openapi.json": spec,
		"docs.go":      fmt.Appendf(nil, handlerSource, cfg.Package),
	}
	for name, content := range docs {
		files["docs/"+name] = content
	}

	return files, nil
}

func document(ctx context.Context, root string, cfg *Config, warn func(string)) (*openapi.Document, error) {
	switch cfg.Framework {
	case "laravel":
		bootstrap := cfg.Laravel.Bootstrap
		if bootstrap == "" {
			module, err := modulePath(root)
			if err != nil {
				return nil, err
			}
			bootstrap = module + "/bootstrap"
		}
		routes, err := laravel.Routes(ctx, root, bootstrap)
		if err != nil {
			return nil, err
		}

		return laravel.Generate(ctx, laravel.Config{
			Dir:             root,
			Patterns:        cfg.Patterns,
			Routes:          routes,
			Include:         cfg.Include,
			Exclude:         cfg.Exclude,
			Info:            cfg.Info,
			Servers:         cfg.Servers,
			SecuritySchemes: cfg.SecuritySchemes,
			Middleware:      cfg.Middleware,
			Responses:       cfg.Laravel.Responses,
			Warn:            warn,
		})
	case "gin", "echo", "fiber", "chi", "net/http":
		module, err := modulePath(root)
		if err != nil {
			return nil, err
		}
		return router.Generate(ctx, router.Config{
			Dir:             root,
			Patterns:        cfg.Patterns,
			Include:         cfg.Include,
			Exclude:         cfg.Exclude,
			SkipPackages:    []string{module + "/" + filepath.ToSlash(filepath.Clean(cfg.Output))},
			Info:            cfg.Info,
			Servers:         cfg.Servers,
			SecuritySchemes: cfg.SecuritySchemes,
			Middleware:      cfg.Middleware,
			ValidateTag:     cfg.ValidateTag,
			Warn:            warn,
		})
	}

	return nil, fmt.Errorf("unknown framework %q", cfg.Framework)
}

func modulePath(root string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", err
	}
	if path := modfile.ModulePath(data); path != "" {
		return path, nil
	}

	return "", fmt.Errorf("%s has no module line", filepath.Join(root, "go.mod"))
}

// Write writes the files under root and removes Markdown and text files in
// the docs directory that the files no longer include, such as the page of a
// tag that's gone.
func Write(root string, cfg *Config, files map[string][]byte) error {
	dir := filepath.Join(root, cfg.Output)
	stale, err := leftovers(dir, files)
	if err != nil {
		return err
	}
	for _, name := range stale {
		if err := os.Remove(filepath.Join(dir, filepath.FromSlash(name))); err != nil {
			return err
		}
	}
	for _, name := range slices.Sorted(keys(files)) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, files[name], 0o644); err != nil {
			return err
		}
	}

	return nil
}

// Diff lists the files under root that don't match: missing, changed, or
// left over from an earlier run. It's empty when everything is up to date.
func Diff(root string, cfg *Config, files map[string][]byte) ([]string, error) {
	dir := filepath.Join(root, cfg.Output)
	stale, err := leftovers(dir, files)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, name := range stale {
		out = append(out, name+" should be removed")
	}
	for _, name := range slices.Sorted(keys(files)) {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		switch {
		case os.IsNotExist(err):
			out = append(out, name+" is missing")
		case err != nil:
			return nil, err
		case !bytes.Equal(data, files[name]):
			out = append(out, name+" is out of date")
		}
	}

	return out, nil
}

func leftovers(dir string, files map[string][]byte) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(dir, "docs"))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		name := "docs/" + e.Name()
		ext := filepath.Ext(e.Name())
		if e.Type().IsRegular() && (ext == ".md" || ext == ".txt") && files[name] == nil {
			out = append(out, name)
		}
	}

	return out, nil
}

func keys[V any](m map[string]V) func(func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

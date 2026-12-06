package laravel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"go.laravel.com/web"
)

const routesProgram = `package main

import (
	"encoding/json"
	"fmt"
	"os"

	laravel "go.laravel.com"

	bootstrap %q
)

func main() {
	app, err := laravel.New(bootstrap.Options())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	routes := app.Routes()
	if err := app.Close(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	data, err := json.Marshal(routes)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(os.Args[1], data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`

// Routes builds the application in dir from the Options function of its
// bootstrap package, such as "app/bootstrap", and returns its routes. It
// compiles and runs a small program inside the module, so the application's
// startup code runs as it does for route:list.
func Routes(ctx context.Context, dir, bootstrap string) ([]web.Route, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp(dir, ".openapi-routes-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	program := filepath.Join(tmp, "main.go")
	if err := os.WriteFile(program, fmt.Appendf(nil, routesProgram, bootstrap), 0o644); err != nil {
		return nil, err
	}
	out := filepath.Join(tmp, "routes.json")

	cmd := exec.CommandContext(ctx, "go", "run", "./"+filepath.Base(tmp), out)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stdout = &stderr
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("listing the routes of %s: %w\n%s", bootstrap, err, stderr.String())
	}

	data, err := os.ReadFile(out)
	if err != nil {
		return nil, err
	}
	var routes []web.Route
	if err := json.Unmarshal(data, &routes); err != nil {
		return nil, fmt.Errorf("reading the route list: %w", err)
	}

	return routes, nil
}

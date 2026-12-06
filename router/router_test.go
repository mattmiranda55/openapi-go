package router_test

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattmiranda55/openapi-go/adapter"
	"github.com/mattmiranda55/openapi-go/openapi"
	"github.com/mattmiranda55/openapi-go/router"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// Each sample app under testdata is its own module with the same API: users,
// their posts, and a health check, registered and handled the way that
// framework's apps usually do it.
var samples = []string{"gin", "echo", "echov5", "fiber", "fiberv3", "chi", "nethttp"}

func TestGenerate(t *testing.T) {
	for _, name := range samples {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("testdata", name)
			var warnings []string
			doc, err := router.Generate(context.Background(), router.Config{
				Dir:          dir,
				Info:         openapi.Info{Title: "Sample", Version: "1.0.0"},
				SkipPackages: []string{"app/api"},
				SecuritySchemes: map[string]*openapi.SecurityScheme{
					"bearer": {Type: "http", Scheme: "bearer"},
				},
				Middleware: map[string]adapter.Middleware{
					"app.auth":         {Responses: []int{401}, Security: "bearer"},
					"app.requireScope": {Responses: []int{403}, Security: "bearer", Scopes: true},
				},
				Warn: func(m string) { warnings = append(warnings, m) },
			})
			if err != nil {
				t.Fatal(err)
			}
			got, err := doc.JSON()
			if err != nil {
				t.Fatal(err)
			}
			for i, w := range warnings {
				warnings[i] = strings.TrimPrefix(w, mustAbs(t, dir)+string(filepath.Separator))
			}
			gotWarnings := []byte(strings.Join(warnings, "\n") + "\n")

			golden := filepath.Join(dir, "openapi.json")
			goldenWarnings := filepath.Join(dir, "warnings.txt")
			if *update {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(goldenWarnings, gotWarnings, 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("openapi.json differs from the golden file; run go test ./router -update and review the diff")
			}
			wantWarnings, err := os.ReadFile(goldenWarnings)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(gotWarnings, wantWarnings) {
				t.Errorf("warnings differ:\n%s\nwant:\n%s", gotWarnings, wantWarnings)
			}
		})
	}
}

func mustAbs(t *testing.T, dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}

	return abs
}

package laravel_test

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/mattmiranda55/openapi-go/adapter"
	"github.com/mattmiranda55/openapi-go/laravel"
	"github.com/mattmiranda55/openapi-go/openapi"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func TestSampleApp(t *testing.T) {
	dir, err := filepath.Abs("testdata/app")
	if err != nil {
		t.Fatal(err)
	}
	routes, err := laravel.Routes(context.Background(), dir, "app/bootstrap")
	if err != nil {
		t.Fatal(err)
	}

	var warnings []string
	doc, err := laravel.Generate(context.Background(), laravel.Config{
		Dir:     dir,
		Routes:  routes,
		Include: []string{"/api/v1/*"},
		Info:    openapi.Info{Title: "Sample API", Version: "1.0.0"},
		Servers: []openapi.Server{{URL: "https://example.test/api/v1"}},
		SecuritySchemes: map[string]*openapi.SecurityScheme{
			"bearer": {Type: "http", Scheme: "bearer", BearerFormat: "token"},
		},
		Middleware: map[string]adapter.Middleware{
			"app/middleware.Authenticate":        {Responses: []int{401}, Security: "bearer"},
			"app/middleware.RequireScope":        {Responses: []int{403}, Security: "bearer", Scopes: true},
			"go.laravel.com/middleware.Throttle": {Responses: []int{429}},
		},
		Responses: []laravel.ResponseHelper{
			{Func: "app/support/api.Item", Status: 200, Wrap: "data"},
			{Func: "app/support/api.Created", Status: 201, Wrap: "data"},
			{Func: "app/support/api.List", Status: 200},
		},
		Warn: func(message string) { warnings = append(warnings, message) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) > 0 {
		t.Errorf("warnings: %q", warnings)
	}

	got, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}

	golden := "testdata/app.openapi.json"
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the document differs from %s; run go test -update and review the diff", golden)
	}
}

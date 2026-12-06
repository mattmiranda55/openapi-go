package markdown_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/mattmiranda55/openapi-go/markdown"
	"github.com/mattmiranda55/openapi-go/openapi"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func TestSampleApp(t *testing.T) {
	data, err := os.ReadFile("../laravel/testdata/app.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc openapi.Document
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}

	again, err := doc.JSON()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(again, data) {
		t.Fatal("the sample document changes when decoded and encoded again")
	}

	files, err := markdown.Render(&doc, markdown.Options{BaseURL: "https://example.test/api/v1/docs/"})
	if err != nil {
		t.Fatal(err)
	}

	dir := "testdata/app"
	if *update {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, content := range files {
			if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("%v (run go test -update to create it)", err)
	}
	var want []string
	for _, e := range entries {
		want = append(want, e.Name())
	}
	var got []string
	for name := range files {
		got = append(got, name)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("files: got %q, want %q", got, want)
	}
	for _, name := range got {
		golden, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(files[name], golden) {
			t.Errorf("%s differs from the golden file; run go test -update and review the diff", name)
		}
	}
}

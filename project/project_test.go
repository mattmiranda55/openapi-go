package project_test

import (
	"context"
	"flag"
	"path/filepath"
	"testing"

	"github.com/mattmiranda55/openapi-go/project"
)

var update = flag.Bool("update", false, "rewrite the sample apps' generated files")

func TestSampleApps(t *testing.T) {
	for _, root := range []string{"../laravel/testdata/app", "../router/testdata/chi"} {
		t.Run(filepath.Base(root), func(t *testing.T) {
			cfg, err := project.Load(filepath.Join(root, project.ConfigFile))
			if err != nil {
				t.Fatal(err)
			}

			var warnings []string
			files, err := project.Generate(context.Background(), root, cfg, func(message string) {
				warnings = append(warnings, message)
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(warnings) > 0 {
				t.Errorf("warnings: %q", warnings)
			}

			if *update {
				if err := project.Write(root, cfg, files); err != nil {
					t.Fatal(err)
				}
			}
			diff, err := project.Diff(root, cfg, files)
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range diff {
				t.Errorf("%s (run go test -update and review the diff)", line)
			}
		})
	}
}

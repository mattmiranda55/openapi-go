// Command openapi writes an application's OpenAPI document, its Markdown docs
// and llms.txt, and a Go package that serves them, from openapi.config.json in
// the application's module root. Add it to the application as a tool:
//
//	go get -tool github.com/mattmiranda55/openapi-go/cmd/openapi
//	go tool openapi generate
//	go tool openapi check
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/mattmiranda55/openapi-go/project"
)

const usage = `usage: openapi <command> [-config path]

commands:
  generate  write the OpenAPI document, the docs and the Go package that serves them
  check     exit with status 1 when the written files are out of date
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	command := os.Args[1]

	flags := flag.NewFlagSet(command, flag.ExitOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	configPath := flags.String("config", project.ConfigFile, "the config file; its directory is the module root")
	flags.Parse(os.Args[2:])

	var err error
	switch command {
	case "generate":
		err = generate(*configPath, false)
	case "check":
		err = generate(*configPath, true)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "openapi:", err)
		os.Exit(1)
	}
}

func generate(configPath string, check bool) error {
	cfg, err := project.Load(configPath)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(filepath.Dir(configPath))
	if err != nil {
		return err
	}

	files, err := project.Generate(context.Background(), root, cfg, func(message string) {
		fmt.Fprintln(os.Stderr, "warning:", message)
	})
	if err != nil {
		return err
	}

	if !check {
		if err := project.Write(root, cfg, files); err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "Wrote %d files to %s.\n", len(files), cfg.Output)

		return nil
	}

	diff, err := project.Diff(root, cfg, files)
	if err != nil {
		return err
	}
	if len(diff) > 0 {
		for _, line := range diff {
			fmt.Fprintf(os.Stderr, "%s/%s\n", cfg.Output, line)
		}

		return fmt.Errorf("the API docs are out of date; run go tool openapi generate")
	}

	return nil
}

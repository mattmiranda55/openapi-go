// Command routes prints the sample app's API routes as JSON for the
// generator's tests.
package main

import (
	"encoding/json"
	"os"

	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/routes"
)

func main() {
	router := routing.New()
	routes.API(router.Prefix("/api/v1"), &config.Config{})

	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(router.Routes()); err != nil {
		panic(err)
	}
}

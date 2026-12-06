# openapi-go

Generates an OpenAPI 3.1 document from a Go API's source code. It reads routes, request structs, validation rules and response types with static analysis, so handlers need no annotations or doc-comment tags.

The first supported router is [Laravel for Go](https://go.laravel.com).

## Install

openapi-go needs Go 1.27 or later. Install it as a [Go tool](https://go.dev/doc/modules/managing-dependencies#tools) of your application by running this in the module root:

```sh
go get -tool github.com/mattmiranda55/openapi-go/cmd/openapi@v0.2.0
```

This adds a `tool` line to your `go.mod` and pins the version in its `require` block, so everyone on the project runs the same generator. Tools build separately from your application, so the generator and its dependencies stay out of your application's binary.

Check that it's installed:

```sh
go tool openapi
```

It prints the list of commands. To upgrade later, run `go get -tool` again with the new version, or with `@latest`. To remove it, run `go get -tool github.com/mattmiranda55/openapi-go/cmd/openapi@none`.

To try it without adding it to `go.mod`, run it from the module root with `go run`:

```sh
go run github.com/mattmiranda55/openapi-go/cmd/openapi@v0.2.0 generate
```

## Usage

Add `openapi.config.json` to the module root:

```json
{
  "framework": "laravel",
  "output": "resources/api",
  "info": {"title": "Example API", "version": "1.0.0"},
  "servers": [{"url": "https://example.com"}],
  "securitySchemes": {
    "bearer": {"type": "http", "scheme": "bearer"}
  },
  "include": ["/api/*"],
  "docs": {"spec": "../openapi.json"},
  "laravel": {
    "middleware": {
      "app/middleware.Authenticate": {"responses": [401], "security": "bearer"},
      "go.laravel.com/middleware.Throttle": {"responses": [429]}
    },
    "responses": [
      {"func": "app/support/api.Item", "status": 200, "wrap": "data"}
    ]
  }
}
```

Then generate:

```sh
go tool openapi generate
```

This writes the following under `output`:

- `openapi.json`
- `docs/llms.txt`, an [llms.txt](https://llmstxt.org) index of the pages
- `docs/llms-full.txt`, every endpoint and schema on one page
- `docs/<tag>.md`, one page per tag, and `docs/schemas.md`
- `docs.go`, a package that embeds these files and serves them from `Handler()`, a plain `http.Handler`. `Spec()` returns the OpenAPI document's bytes for code that reads it at runtime.

Mount the handler once. It serves each file by the last segment of the path, so mount it wherever the files should live. With Laravel for Go, in `routes/api.go`:

```go
route.Handle("GET /openapi.json", apidocs.Handler())
route.Handle("GET /docs/{file}", apidocs.Handler())
```

The generator skips these routes, along with every other standard `http.Handler` route.

`go tool openapi check` exits with status 1 when the files on disk are out of date, for CI.

### Config

| Field | Meaning |
| --- | --- |
| `framework` | The adapter that reads the application. `laravel` is the only one so far. |
| `output` | The directory the files are written to, relative to the module root. It becomes a Go package. |
| `package` | The generated package's name. Defaults to the last element of `output`. |
| `info`, `servers`, `securitySchemes` | Copied into the OpenAPI document. |
| `include`, `exclude` | URI patterns of the routes to document, where `*` matches any text. |
| `docs.baseUrl` | The URL `llms.txt` puts in front of each page's link. Links are relative when empty. |
| `docs.spec` | The link to the OpenAPI document from `llms.txt`. Defaults to `openapi.json`. |
| `laravel.bootstrap` | The package whose `Options()` builds the application. Defaults to `<module>/bootstrap`. |
| `laravel.middleware` | What each middleware adds to an operation: error `responses`, a `security` scheme, and whether its arguments are `scopes`. |
| `laravel.responses` | The application's own response helpers, with the `status` each responds with and the property it `wrap`s the value in. |

The Laravel adapter builds the application from its bootstrap package to read the route list, so it needs whatever the application needs to start, such as a `.env` file.

## Packages

- `openapi`: the OpenAPI 3.1 document model and deterministic JSON output.
- `schema`: turns Go types into JSON Schema, with shared types collected under `components/schemas`.
- `laravel`: the Laravel for Go adapter. It reads the application's routes, loads its packages and infers each operation.
- `markdown`: renders a document as Markdown for AI agents and people.
- `project`: reads `openapi.config.json` and generates, writes and checks every file. The command is a thin wrapper around it.

## License

MIT

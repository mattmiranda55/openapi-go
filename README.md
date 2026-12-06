# openapi-go

Generates an OpenAPI 3.1 document from a Go API's source code. It reads routes, request structs, validation tags and response types with static analysis, so handlers need no annotations or doc-comment tags.

## Supported frameworks

| Framework | `framework` value | Versions |
| --- | --- | --- |
| [gin](https://github.com/gin-gonic/gin) | `gin` | v1 |
| [echo](https://echo.labstack.com) | `echo` | v4 and v5 |
| [fiber](https://gofiber.io) | `fiber` | v2 and v3 |
| [chi](https://go-chi.io) | `chi` | v5 |
| `net/http` | `net/http` | Go 1.22 and later patterns, such as `GET /users/{id}` |
| [Laravel for Go](https://go.laravel.com) | `laravel` | v0.2 |

The same generator reads all of them. For each route it finds:

- The method and full path, following groups, `Route` callbacks, chi's `Mount`, fiber's `Mount` and sub-muxes behind `http.StripPrefix` back to where the router is made.
- The middleware on the route, its groups and its router, for security requirements and error responses.
- Path, query and header parameters, from bind calls such as `c.ShouldBindQuery(&q)` or `c.Bind(&req)` and from reads such as `c.Param("id")`, `c.Query("page")` or `r.PathValue("id")`. A read wrapped in `strconv.Atoi` or `uuid.Parse` gets that type.
- The request body, from bind and parse calls such as `c.ShouldBindJSON(&req)`, `c.BodyParser(&req)` or `json.NewDecoder(r.Body).Decode(&req)`, and form fields and file uploads read one at a time.
- Validation rules from [validator](https://github.com/go-playground/validator) tags, such as `required`, `min`, `max`, `oneof`, `email` and `dive`, as schema constraints.
- Each response's status and body, from calls such as `c.JSON(http.StatusCreated, user)`, `c.Status(201).JSON(user)` or `w.WriteHeader` followed by `json.NewEncoder(w).Encode(v)`. Your own helpers that take the context or `http.ResponseWriter` are read too, so `writeJSON(w, http.StatusOK, users)` documents a 200 with the users' schema.
- Errors the framework writes for you, such as `echo.ErrNotFound`, `fiber.NewError(400, ...)` or a failed gin `BindJSON`, in that framework's format.
- The summary and description from the handler's doc comment, or names like "List users" and "Get user" from the method and path.

## Install

openapi-go needs Go 1.27 or later. Install it as a [Go tool](https://go.dev/doc/modules/managing-dependencies#tools) of your application by running this in the module root:

```sh
go get -tool github.com/mattmiranda55/openapi-go/cmd/openapi@latest
```

This adds a `tool` line to your `go.mod` and pins the version in its `require` block, so everyone on the project runs the same generator. Tools build separately from your application, so the generator and its dependencies stay out of your application's binary.

Check that it's installed:

```sh
go tool openapi
```

It prints the list of commands. To upgrade later, run `go get -tool` again. To remove it, run `go get -tool github.com/mattmiranda55/openapi-go/cmd/openapi@none`.

To try it without adding it to `go.mod`, run it from the module root with `go run`:

```sh
go run github.com/mattmiranda55/openapi-go/cmd/openapi@latest generate
```

## Usage

Add `openapi.config.json` to the module root. For a gin application:

```json
{
  "framework": "gin",
  "output": "apidocs",
  "info": {"title": "Example API", "version": "1.0.0"},
  "servers": [{"url": "https://example.com"}],
  "securitySchemes": {
    "bearer": {"type": "http", "scheme": "bearer"}
  },
  "include": ["/api/*"],
  "middleware": {
    "example.com/app/middleware.Auth": {"responses": [401], "security": "bearer"},
    "example.com/app/middleware.RequireScope": {"responses": [403], "security": "bearer", "scopes": true}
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

Run `go tool openapi check` in CI. It exits with status 1 when the files on disk are out of date.

### Serving the docs

After the first `generate`, mount the handler once. It serves each file by the last segment of the request's path, so mount it wherever the files should live. Routes served by the generated package are left out of the document.

gin:

```go
docs := gin.WrapH(apidocs.Handler())
r.GET("/openapi.json", docs)
r.GET("/docs/:file", docs)
```

echo:

```go
docs := echo.WrapHandler(apidocs.Handler())
e.GET("/openapi.json", docs)
e.GET("/docs/:file", docs)
```

fiber, with `github.com/gofiber/fiber/v3/middleware/adaptor` (or `v2`):

```go
docs := adaptor.HTTPHandler(apidocs.Handler())
app.Get("/openapi.json", docs)
app.Get("/docs/:file", docs)
```

chi:

```go
r.Method(http.MethodGet, "/openapi.json", apidocs.Handler())
r.Method(http.MethodGet, "/docs/{file}", apidocs.Handler())
```

net/http:

```go
mux.Handle("GET /openapi.json", apidocs.Handler())
mux.Handle("GET /docs/{file}", apidocs.Handler())
```

Laravel for Go, in `routes/api.go`:

```go
route.Handle("GET /openapi.json", apidocs.Handler())
route.Handle("GET /docs/{file}", apidocs.Handler())
```

### Middleware

The generator can't tell what a middleware does, so `middleware` in the config says it. Each key is the qualified name of the function the middleware calls or refers to, such as `example.com/app/middleware.Auth` for `r.Use(middleware.Auth)` or `middleware.Auth(secret)`. A `*` in a key matches any text. Each entry can list:

- `responses`: the error statuses the middleware may answer with, such as 401 or 429.
- `security`: the name of the security scheme it enforces.
- `scopes`: when true, the middleware's string arguments are the scopes it requires, as in `RequireScope("posts:write")`.

For Laravel for Go, keys are the names in the route list, such as `go.laravel.com/middleware.Throttle`.

### What it skips

The generator prints a warning and leaves a route out when it can't document it:

- The path or method isn't a constant.
- The route answers every method, such as gin's `Any`, fiber's `All` or a `net/http` pattern without a method.
- The router can't be traced back to where it's made, or the handler isn't in the loaded packages.

### Config

| Field | Meaning |
| --- | --- |
| `framework` | The adapter that reads the application: `gin`, `echo`, `fiber`, `chi`, `net/http` or `laravel`. |
| `output` | The directory the files are written to, relative to the module root. It becomes a Go package. |
| `package` | The generated package's name. Defaults to the last element of `output`. |
| `info`, `servers`, `securitySchemes` | Copied into the OpenAPI document. |
| `include`, `exclude` | Path patterns of the routes to document, where `*` matches any text. |
| `patterns` | The packages to load. Defaults to `./...`. |
| `middleware` | What each middleware adds to an operation. See [Middleware](#middleware). |
| `validateTag` | The struct tag that holds validation rules. Defaults to `binding` for gin and `validate` for the others. |
| `docs.baseUrl` | The URL `llms.txt` puts in front of each page's link. Links are relative when empty. |
| `docs.spec` | The link to the OpenAPI document from `llms.txt`. Defaults to `openapi.json`. |
| `laravel.bootstrap` | The package whose `Options()` builds the application. Defaults to `<module>/bootstrap`. |
| `laravel.responses` | The application's own response helpers, with the `status` each responds with and the property it `wrap`s the value in. |

The Laravel for Go adapter builds the application from its bootstrap package to read the route list, so it needs whatever the application needs to start, such as a `.env` file. The other adapters only read source.

## Packages

- `openapi`: the OpenAPI 3.1 document model and deterministic JSON output.
- `schema`: turns Go types into JSON Schema, with shared types collected under `components/schemas`.
- `router`: the adapter for gin, echo, fiber, chi and `net/http`. It finds route registrations in the source and infers each operation from its handler.
- `laravel`: the Laravel for Go adapter. It reads the application's route list, loads its packages and infers each operation.
- `adapter`: settings the adapters share, such as `Middleware`.
- `markdown`: renders a document as Markdown for AI agents and people.
- `project`: reads `openapi.config.json` and generates, writes and checks every file. The command is a thin wrapper around it.

## License

MIT

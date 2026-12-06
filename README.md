# openapi-go

Generates an OpenAPI 3.1 document from a Go API's source code. It reads routes, request structs, validation rules and response types with static analysis, so handlers need no annotations or doc-comment tags.

The first supported router is [Laravel for Go](https://go.laravel.com).

## Packages

- `openapi`: the OpenAPI 3.1 document model and deterministic JSON output.
- `schema`: turns Go types into JSON Schema, with shared types collected under `components/schemas`.
- `laravel`: the Laravel for Go adapter. It takes the application's route list, loads its packages and infers each operation.
- `markdown`: renders a document as Markdown for AI agents and people. It writes an [llms.txt](https://llmstxt.org) index, an `llms-full.txt` with everything on one page, one page per tag and a `schemas.md`.

## Command

```sh
laravel route:list --json --middleware > routes.json
openapi-go -dir . -routes routes.json -config openapi.config.json -o openapi.json -docs docs
```

The config file holds `laravel.Config`'s fields as JSON. `-docs-url` sets the URL that `llms.txt` links to the pages under, and `-spec-url` sets the link to the OpenAPI document.

## License

MIT

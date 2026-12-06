# openapi-go

Generates an OpenAPI 3.1 document from a Go API's source code. It reads routes, request structs, validation rules and response types with static analysis, so handlers need no annotations or doc-comment tags.

The first supported router is [Laravel for Go](https://go.laravel.com).

## Packages

- `openapi`: the OpenAPI 3.1 document model and deterministic JSON output.
- `schema`: turns Go types into JSON Schema, with shared types collected under `components/schemas`.
- `laravel`: the Laravel for Go adapter. It takes the application's route list, loads its packages and infers each operation.

## License

MIT

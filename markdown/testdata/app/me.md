# Me

> Reference for the Sample API, version 1.0.0.

Base URL: `https://example.test/api/v1`.
Authenticate with an `Authorization: Bearer <token>` header. Token format: token.

## Show me

`GET /api/v1/me`

Requires authentication.

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | Object with `data` ([User](schemas.md#user)) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

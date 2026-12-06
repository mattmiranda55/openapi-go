# Posts

> Reference for the Sample, version 1.0.0.

Authenticate with an `Authorization: Bearer <token>` header.

## Publishes a post for the signed in user

`POST /api/v1/posts`

Requires the `posts:write` scope.

### Header parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `Idempotency-Key` | string | No |  |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 201 | [Post](schemas.md#post) | Created |
| 400 | [APIError](schemas.md#apierror) | Bad Request |
| 401 | string | Unauthorized |
| 403 | string | Forbidden |

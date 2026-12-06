# Users

> Reference for the Sample, version 1.0.0.

Authenticate with an `Authorization: Bearer <token>` header.

## List users

`GET /api/v1/users`

### Query parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `page` | integer (int64) | No |  |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | Object with `data` (Array of [User](schemas.md#user)), `page` (integer (int64)) | OK |
| 400 | [APIError](schemas.md#apierror) | Bad Request |

## Create user

`POST /api/v1/users`

Requires authentication.

### Request body

Send `application/json`: [CreateUserRequest](schemas.md#createuserrequest).

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 201 | [User](schemas.md#user) | Created |
| 400 | [APIError](schemas.md#apierror) | Bad Request |
| 401 | string | Unauthorized |

## Get user

`GET /api/v1/users/{id}`

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) | Yes |  |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | [User](schemas.md#user) | OK |
| 404 | string | Not Found |

## Update user

`PUT /api/v1/users/{id}`

Requires authentication.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | Yes |  |

### Request body

Send `application/json`: [CreateUserRequest](schemas.md#createuserrequest).

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | [User](schemas.md#user) | OK |
| 400 | [APIError](schemas.md#apierror) | Bad Request |
| 401 | string | Unauthorized |

## Delete user

`DELETE /api/v1/users/{id}`

Requires authentication.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | string | Yes |  |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 204 | None | No Content |
| 401 | string | Unauthorized |

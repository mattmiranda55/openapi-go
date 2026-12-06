# Contacts

> Reference for the Sample API, version 1.0.0.

Base URL: `https://example.test/api/v1`.
Authenticate with an `Authorization: Bearer <token>` header. Token format: token.

## List contacts

`GET /api/v1/contacts`

Requires the `contacts:read` scope.

### Query parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `search` | string | No |  |
| `status` | string, one of `lead`, `customer`, `archived` | No |  |
| `company_id` | integer (int64) | No |  |
| `per_page` | integer (int64) | No |  |
| `sort` | string, one of `name`, `-name`, `created_at`, `-created_at` | No |  |
| `cursor` | string | No | The cursor of the page to read, from next_cursor or prev_cursor. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | [ContactCursorPage](schemas.md#contactcursorpage) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 403 | [Error](schemas.md#error) | The request isn't allowed to do this. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Create contact

`POST /api/v1/contacts`

Requires the `contacts:read` and `contacts:write` scopes.

### Request body

Send `application/json` with these fields.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | Yes | The contact's full name. At most 255 characters. |
| `email` | string (email) or null | No | Must be unique in contacts.email. |
| `status` | string, one of `lead`, `customer` | Yes |  |
| `company_id` | integer (int64) or null | No | Must exist in companies.id. |
| `website` | string (uri) | No |  |
| `tags` | Array of string | No | At most 10 items. Items must be distinct. Each item: At most 50 characters. |
| `birth_date` | string (date) or null | No |  |
| `score` | integer (int64) | No | Minimum 0. Maximum 100. |
| `address` | Object or null | No |  |
| `address.street` | string | Yes | At most 255 characters. |
| `address.city` | string | Yes |  |
| `address.country` | string | Yes | Exactly 2 characters. |
| `notes` | string | No | Required in some cases. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 201 | Object with `data` ([Contact](schemas.md#contact)) | Created |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 403 | [Error](schemas.md#error) | The request isn't allowed to do this. |
| 422 | [ValidationError](schemas.md#validationerror) | The input failed validation. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Contact by slug

`GET /api/v1/contacts/by-slug/{contact}`

Requires the `contacts:read` scope.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `contact` | string | Yes | The contact's slug. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | [Contact](schemas.md#contact) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 403 | [Error](schemas.md#error) | The request isn't allowed to do this. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Show contact

`GET /api/v1/contacts/{contact}`

Requires the `contacts:read` scope.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `contact` | integer (int64) | Yes | The contact's ID. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | Object with `data` ([Contact](schemas.md#contact)) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 403 | [Error](schemas.md#error) | The request isn't allowed to do this. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Update contact

`PATCH /api/v1/contacts/{contact}`

Requires the `contacts:read` and `contacts:write` scopes.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `contact` | integer (int64) | Yes | The contact's ID. |

### Request body

Send `application/json` with these fields.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | No | At most 255 characters. |
| `email` | string (email) or null | No | Must be unique in contacts.email. |
| `status` | string, one of `lead`, `customer`, `archived` | No |  |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | Object with `data` ([Contact](schemas.md#contact)) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 403 | [Error](schemas.md#error) | The request isn't allowed to do this. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 422 | [ValidationError](schemas.md#validationerror) | The input failed validation. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Delete contact

`DELETE /api/v1/contacts/{contact}`

Requires the `contacts:read` and `contacts:write` scopes.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `contact` | integer (int64) | Yes | The contact's ID. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 204 | None | No Content |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 403 | [Error](schemas.md#error) | The request isn't allowed to do this. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Moves a contact out of the active list

`POST /api/v1/contacts/{contact}/archive`

An archived contact keeps its notes and tasks and can be restored later.

Requires the `contacts:read` and `contacts:write` scopes.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `contact` | integer (int64) | Yes | The contact's ID. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | Object with `data` ([Contact](schemas.md#contact)) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 403 | [Error](schemas.md#error) | The request isn't allowed to do this. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 409 | [Error](schemas.md#error) | Conflict |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

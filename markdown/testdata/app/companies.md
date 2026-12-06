# Companies

> Reference for the Sample API, version 1.0.0.

Base URL: `https://example.test/api/v1`.
Authenticate with an `Authorization: Bearer <token>` header. Token format: token.

## List companies

`GET /api/v1/companies`

Requires authentication.

### Query parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `page` | integer | No | The page number, from 1. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | [CompanyPage](schemas.md#companypage) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Create company

`POST /api/v1/companies`

Requires authentication.

### Request body

Send `application/json` with these fields.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | Yes | Must be unique in companies.name. At least 2 characters. At most 120 characters. |
| `domain` | string or null | No | Matches `^[a-z0-9.-]+$`. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 201 | [Company](schemas.md#company) | Created |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 422 | [ValidationError](schemas.md#validationerror) | The input failed validation. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Show company

`GET /api/v1/companies/{company}`

Requires authentication.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `company` | integer (int64) | Yes | The company's ID. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | [Company](schemas.md#company) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Update company

`PATCH /api/v1/companies/{company}`

PUT works the same way.

Requires authentication.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `company` | integer (int64) | Yes | The company's ID. |

### Request body

Send `application/json` with these fields.

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | Yes | Must be unique in companies.name. At least 2 characters. At most 120 characters. |
| `domain` | string or null | No | Matches `^[a-z0-9.-]+$`. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 200 | [Company](schemas.md#company) | OK |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 422 | [ValidationError](schemas.md#validationerror) | The input failed validation. |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

## Delete company

`DELETE /api/v1/companies/{company}`

Requires authentication.

### Path parameters

| Name | Type | Required | Description |
| --- | --- | --- | --- |
| `company` | integer (int64) | Yes | The company's ID. |

### Responses

| Status | Body | Description |
| --- | --- | --- |
| 204 | None | No Content |
| 401 | [Error](schemas.md#error) | The request has no valid bearer token. |
| 404 | [Error](schemas.md#error) | A record in the path doesn't exist. |
| 409 | [Error](schemas.md#error) | Conflict |
| 429 | [Error](schemas.md#error) | Too many requests. Wait for the time in the Retry-After header. |

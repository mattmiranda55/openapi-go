# Schemas

> The objects that requests and responses in the Sample API use.

## Company

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) | Yes |  |
| `name` | string | Yes |  |
| `domain` | string or null | Yes |  |
| `created_at` | string (date-time) | Yes |  |
| `updated_at` | string (date-time) | Yes |  |

## CompanyPage

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `current_page` | integer | Yes |  |
| `data` | Array of [Company](#company) | Yes |  |
| `first_page_url` | string | Yes |  |
| `from` | integer or null | Yes |  |
| `last_page` | integer | Yes |  |
| `last_page_url` | string | Yes |  |
| `links` | Array of objects | Yes |  |
| `links[].url` | string or null | Yes |  |
| `links[].label` | string | Yes |  |
| `links[].page` | integer or null | No |  |
| `links[].active` | boolean | Yes |  |
| `next_page_url` | string or null | Yes |  |
| `path` | string | Yes |  |
| `per_page` | integer | Yes |  |
| `prev_page_url` | string or null | Yes |  |
| `to` | integer or null | Yes |  |
| `total` | integer | Yes |  |

## Contact

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) | Yes |  |
| `company_id` | integer (int64) or null | Yes |  |
| `name` | string | Yes |  |
| `email` | string or null | Yes |  |
| `status` | string, one of `lead`, `customer`, `archived` | Yes |  |
| `slug` | string | Yes |  |
| `birth_date` | string (date-time) or null | Yes |  |
| `created_at` | string (date-time) | Yes |  |
| `updated_at` | string (date-time) | Yes |  |
| `company` | [Company](#company) or null | No |  |

## ContactCursorPage

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `data` | Array of [Contact](#contact) | Yes |  |
| `path` | string | Yes |  |
| `per_page` | integer | Yes |  |
| `next_cursor` | string or null | Yes |  |
| `next_page_url` | string or null | Yes |  |
| `prev_cursor` | string or null | Yes |  |
| `prev_page_url` | string or null | Yes |  |

## Error

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `message` | string | Yes |  |

## User

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) | Yes |  |
| `name` | string | Yes |  |
| `email` | string | Yes |  |

## ValidationError

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `message` | string | Yes |  |
| `errors` | Map of string to Array of string | Yes | The messages for each invalid field, keyed by its path, such as address.city or tags.0. |

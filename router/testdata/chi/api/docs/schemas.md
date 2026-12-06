# Schemas

> The objects that requests and responses in the Sample use.

## APIError

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `message` | string | Yes |  |

## CreateUserRequest

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `name` | string | Yes | At least 2 characters. At most 100 characters. |
| `email` | string (email) | Yes |  |

## Post

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) | Yes |  |
| `title` | string | Yes |  |

## User

| Field | Type | Required | Description |
| --- | --- | --- | --- |
| `id` | integer (int64) | Yes |  |
| `name` | string | Yes |  |
| `email` | string | Yes |  |

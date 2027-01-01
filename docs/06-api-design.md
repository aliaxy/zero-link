# API Design

## HTTP Conventions

- Management handlers return JSON.
- Redirects use HTTP 302 on success and plain text on errors.
- Internal technical errors are logged server-side and exposed as stable public error codes.
- Login, refresh and logout require the [session headers](#authentication-and-token-configuration).
  Other management endpoints require `Authorization: Bearer <access_token>`.
- The [admin client](../web/admin/README.md#sessions) and [HTTP examples](../tests/httpyac/README.md)
  use the same cookie flow.

## Response Envelope

Management handlers wrap response data as shown below. Most successes use `OK`.
The stats endpoint uses `SUCCESS`. Logout or password change returns code and message only.

Success:

```json
{
  "code": "OK",
  "message": "ok",
  "data": {}
}
```

Error:

```json
{
  "code": "NOT_FOUND",
  "message": "short link not found"
}
```

Common public error codes:

- `OK`: request completed successfully.
- `INVALID_ARGUMENT`: request body, path parameter, or query parameter is invalid.
- `UNAUTHENTICATED`: access token is missing, malformed or invalid.
- `PERMISSION_DENIED`: authenticated administrator is not allowed to perform the action.
- `NOT_FOUND`: requested short link does not exist or is soft deleted.
- `CONFLICT`: custom short code already exists.
- `INTERNAL`: unexpected server-side failure.

## Authentication And Token Configuration

The API verifies the signed access JWT, including `admin_id`, `username`, `sid`,
`iat` and `exp`. Every protected request then checks the owner and session on
the MySQL primary through `ValidateAdminSession`. Session loss takes effect on
the next check. Public redirects skip this RPC.

Use the browser's external origin and paths. The proxy strips `/api` before routing.
Login, refresh and logout require exactly one `Origin` matching `Auth.PublicOrigin`
and one `X-Zero-Link-CSRF: 1` header. Omit query parameters. The API sets a
host-only `zero_link_refresh` cookie with `HttpOnly`, `SameSite=Strict`, an absolute
expiry and the configured public path. Production requires HTTPS and `Secure`.
See [startup settings](08-security-design.md#startup-config-validation).

For owner-triggered protected requests send `X-Zero-Link-Activity: foreground`.
Omit it on automated reads and recovery. The response header
`X-Zero-Link-Idle-Expires-At` carries the current idle deadline after successful
authorization. Login, refresh and protected responses use `Cache-Control: no-store`.

| HTTP | Code                       | Client action                                                                                                       |
| ---- | -------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| 400  | `INVALID_ARGUMENT`         | Correct invalid values such as passwords over 72 bytes.                                                             |
| 400  | `BAD_REQUEST`              | Correct malformed input or unexpected session bodies.                                                               |
| 401  | `INVALID_CREDENTIALS`      | Check the login credentials.                                                                                        |
| 401  | `UNAUTHENTICATED`          | Supply a valid, session-bound Bearer JWT.                                                                           |
| 401  | `ACCESS_EXPIRED`           | Only this code allows renewal after a protected request. Retry a query once, never replay writes.                   |
| 401  | `SESSION_INVALID`          | Sign in again. The session or refresh cookie is missing, expired, revoked or invalid.                               |
| 403  | `CURRENT_PASSWORD_INVALID` | Ask for the current password again.                                                                                 |
| 403  | `ORIGIN_REJECTED`          | Check the origin and dedicated request header.                                                                      |
| 429  | `RATE_LIMITED`             | Wait for the shared login and refresh quota to reset.                                                               |
| 503  | `SERVICE_UNAVAILABLE`      | Pause protected work. Allow explicit retry after recovery.                                                          |
| 503  | `OUTCOME_UNKNOWN`          | The mutation may have committed. Never retry rotation. Require login or verify credentials after a password change. |

Treat lost mutation responses and unrecognized gateway errors as ambiguous.
Keep logout pending until confirmed. Do not restore a pending session.

## Management HTTP API

### POST /admin/login

Send JSON with `username` and `password`. Success creates an independent session,
sets the refresh cookie and returns HTTP 200 with this `data` shape.

```json
{
  "access_token": "<jwt>",
  "access_token_expires_at": "2026-06-17T08:00:00Z",
  "idle_expires_at": "2026-06-17T08:15:00Z",
  "absolute_expires_at": "2026-06-17T15:45:00Z",
  "admin": { "id": 1, "username": "admin", "status": 1, "created_at": "2026-06-01T00:00:00Z" }
}
```

The SPA requires `id` and `username`. The [API definition](../services/link-api/api/link.api)
marks `status` and `created_at` as optional. The current server emits both, so the
[shared fixture](../tests/integration/testdata/session.json) records both for the wire check.

### POST /admin/refresh

Send an empty request with the cookie. Success replaces the cookie and returns the
same data shape as login. Rotation leaves both session deadlines unchanged.
Presenting an already consumed credential revokes that login, including any
winning concurrent rotation. An unknown value cannot revoke a session.

### POST /admin/logout

Send an empty request with the cookie. No access JWT is needed. A successful
response expires the cookie at its original path. Repeated logout succeeds,
including after the cookie has been deleted. Other logins remain valid.

### PATCH /admin/password

Send the Bearer JWT and JSON fields `old_password` and `new_password`.
Success changes the password and revokes every session in one transaction,
expires the cookie and requires a new login on every device. Already authorized
business requests can complete.

### GET /admin/profile

Returns the authenticated administrator profile.

Authentication:

- Required.
- The request must include `Authorization: Bearer <jwt>`.

Response data:

```json
{
  "id": 1,
  "username": "admin",
  "status": 1,
  "created_at": "2026-05-27T12:00:00Z"
}
```

Errors:

- `UNAUTHENTICATED` for missing or invalid bearer token.
- `SESSION_INVALID` for a missing or inactive administrator or a revoked session.
- `ACCESS_EXPIRED` for a signed, expired token whose owner and session remain active.

### POST /admin/links

Creates a short link for management use.

Authentication:

- Required.

Request:

```json
{
  "origin_url": "https://example.com/page",
  "code": "campaign1",
  "title": "Campaign 1",
  "description": "Optional note",
  "expire_at": "2030-12-31T23:59:59Z"
}
```

Validation:

- `origin_url` is required and must be an absolute `http` or `https` URL.
- `code` is optional.
- When `code` is omitted, the system generates a 6-character base62 code using `crypto/rand`.
- Custom codes must be 3-32 characters.
- Custom codes may contain ASCII letters, digits, `_`, and `-`.
- Reserved words are rejected so management and future system routes cannot be shadowed.
- `title` and `description` are optional.
- `expire_at` is optional. If supplied, use a future timestamp when replaying the example.

Response data:

```json
{
  "id": 1001,
  "code": "campaign1",
  "origin_url": "https://example.com/page",
  "title": "Campaign 1",
  "description": "Optional note",
  "status": 1,
  "expire_at": "2030-12-31T23:59:59Z",
  "created_by": 1,
  "created_at": "2026-05-27T12:00:00Z",
  "updated_at": "2026-05-27T12:00:00Z"
}
```

Errors:

- `INVALID_ARGUMENT` for invalid URL, invalid code, reserved word or invalid expiration.
- `CONFLICT` when a custom code is already present or reserved after archival.
- `UNAUTHENTICATED` for missing or invalid bearer token.

### GET /admin/links

Returns paginated short-link summaries.

Authentication:

- Required.

Query parameters:

- `page`: optional positive integer, defaults to `1`.
- `page_size`: optional positive integer, defaults to `20`, maximum `100`.
- `status`: optional status filter.
- `keyword`: optional search term matched against code, title, or origin URL.

Response data:

```json
{
  "items": [
    {
      "id": 1001,
      "code": "campaign1",
      "origin_url": "https://example.com/page",
      "title": "Campaign 1",
      "status": 1,
      "expire_at": "2030-12-31T23:59:59Z",
      "created_at": "2026-05-27T12:00:00Z",
      "updated_at": "2026-05-27T12:00:00Z"
    }
  ],
  "page": 1,
  "page_size": 20,
  "total": 1
}
```

Errors:

- `INVALID_ARGUMENT` for invalid pagination or filter values.
- `UNAUTHENTICATED` for missing or invalid bearer token.

### GET /admin/links/{id}

Returns one short link by ID.

Authentication:

- Required.

Response data:

```json
{
  "id": 1001,
  "code": "campaign1",
  "origin_url": "https://example.com/page",
  "title": "Campaign 1",
  "description": "Optional note",
  "status": 1,
  "expire_at": "2030-12-31T23:59:59Z",
  "created_by": 1,
  "created_at": "2026-05-27T12:00:00Z",
  "updated_at": "2026-05-27T12:00:00Z"
}
```

Errors:

- `INVALID_ARGUMENT` for invalid ID.
- `NOT_FOUND` for missing or soft-deleted links.
- `UNAUTHENTICATED` for missing or invalid bearer token.

### PATCH /admin/links/{id}

Updates mutable short-link fields.

Authentication:

- Required.

Request:

```json
{
  "origin_url": "https://example.com/updated-page",
  "title": "Updated title",
  "description": "Updated note",
  "status": 1,
  "expire_at": "2030-12-31T23:59:59Z"
}
```

Rules:

- `code` is immutable and must not be accepted as an update field.
- Mutable fields are `origin_url`, `title`, `description`, `status`, and `expire_at`.
- Updating a link invalidates the Redis cache for both the id and code keys.

Errors:

- `INVALID_ARGUMENT` for invalid ID or invalid mutable field values.
- `NOT_FOUND` for missing or soft-deleted links.
- `UNAUTHENTICATED` for missing or invalid bearer token.

### DELETE /admin/links/{id}

Soft deletes a short link.

Authentication:

- Required.

Response data:

```json
{
  "id": 1001,
  "deleted": true
}
```

Rules:

- Deletion sets `deleted_at`.
- Soft-deleted links are hidden from normal management list and detail reads.
- Soft-deleted links return `404 Not Found` on redirect.

Errors:

- `INVALID_ARGUMENT` for invalid ID.
- `NOT_FOUND` for missing or already soft-deleted links.
- `UNAUTHENTICATED` for missing or invalid bearer token.

## RPC Methods

API handlers own HTTP parsing, response envelopes, and JWT creation or validation. RPC logic owns credential
verification, data validation, MySQL-backed mutations, and analytics recording.

### Session operations

Login uses `CreateAdminSession`. Protected requests use `ValidateAdminSession`,
including the profile read. `RotateAdminSession` and `RevokeAdminSession`
receive only credential digests. `ChangeSessionPassword` binds the change to
the authenticated session. See [transaction ordering](22-m1-admin-sessions.md#ordering-and-failure-cases).
The following legacy admin RPCs remain available internally.

### AuthenticateAdmin

Authenticates administrator credentials and returns token subject data for API token creation.

Input:

- `username`
- `password`

Output:

- administrator ID
- username
- status

Errors:

- invalid credentials
- inactive administrator

### GetAdminProfile

Fetches the authenticated administrator profile by administrator ID.

### ChangePassword

This internal RPC verifies the old password and commits the new bcrypt hash and
revocation of all owner sessions in one transaction. The HTTP route uses
`ChangeSessionPassword` to also require a live session.

Input:

- `admin_id`
- `old_password`
- `new_password`

Errors:

- `InvalidArgument` for a nonpositive ID, an empty password or a replacement over 72 bytes.
- `Unauthenticated` for a missing or inactive owner, stale verification or an incorrect old password.
- `Aborted` for a storage failure before commit and `Unknown` when the commit outcome is uncertain.

### CreateShortLink

Creates a link, validates URL and code, generates a 6-character base62 code when code is omitted, and returns the
created link.

### ListShortLinks

Returns paginated, non-deleted short-link summaries for management APIs.

### GetShortLink

Fetches non-deleted link details by ID.

### UpdateShortLink

Updates mutable link fields and invalidates the Redis cache for the updated link.

### DeleteShortLink

Soft deletes a short link by setting `deleted_at`.

## Analytics HTTP API

### GET /admin/links/{id}/stats

Returns stored daily PV/UV rows for a short link. The UTC date bounds are
inclusive. See [HTTP examples](../tests/httpyac/README.md) for polling after a 302.

Authentication:

- Required.

Query parameters:

- `from`: optional start date in `2006-01-02` format, defaults to 30 days ago.
- `to`: optional end date in `2006-01-02` format, defaults to today.

Response data:

```json
{
  "link_id": 1001,
  "items": [
    {
      "stat_date": "2026-05-15",
      "pv": 42,
      "uv": 7
    }
  ]
}
```

Errors:

- `INVALID_ARGUMENT` for invalid date range (from > to, or range exceeds 90 days).
- `UNAUTHENTICATED` for missing or invalid bearer token.

## Redirect API

### GET /{code}

Results:

- `302 Found` with `Location` for active links.
- `404 Not Found` for missing or soft-deleted links.
- `403 Forbidden` for disabled links.
- `410 Gone` for expired links.
- `429 Too Many Requests` on quota rejection or limiter error.

Notes:

- `AnalyticsMiddleware` dispatches a `RecordVisit` job to a bounded worker pool (8 workers, 2 000-slot
  channel) after every 302 response. Events are dropped when the buffer is full rather than spawning
  unbounded goroutines.
- Non-302 responses are not recorded.

## Analytics RPC Methods

### ResolveShortLink

Resolves a code into redirect data and domain status using a Redis-cached model.

### RecordVisit

Records a visit event. Accepts raw IP and hashes it server-side with HMAC-SHA256. Failure is logged but does not block redirects.

### GetLinkStats

Returns daily PV/UV rows for a link between two dates. Defaults span today minus 30 days through today.
The dates may differ by at most 90 days.

## Health Checks

### GET /healthz

Returns process liveness. This endpoint should not fail only because MySQL or Redis is temporarily unavailable.

### GET /readyz

Returns readiness. It checks dependencies needed to serve traffic, including RPC, MySQL, and Redis.

## Generation Boundary

Stage 5 API and RPC contracts have generated go-zero skeleton code. Future contract changes must update
the `.api` or `.proto` source first, then run the approved `goctl` generation commands from the repository
root. Do not handwrite generated service code.

API generation must use `--style gozero` to match the existing camelCase file naming convention.

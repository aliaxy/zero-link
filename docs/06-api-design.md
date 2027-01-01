# API Design

## HTTP Conventions

- Management handlers return JSON. The login and refresh limiter can return plain-text HTTP 429.
- Redirects use HTTP 302 on success and plain text on errors.
- Internal technical errors are logged server-side and exposed as stable public error codes.
- Login uses credentials and refresh uses a refresh token in the request body.
  All other management endpoints require `Authorization: Bearer <access_token>`.
- The separate SPA still expects a single token. See [M1 limitations](21-m0-verification.md).

## Response Envelope

The [shared limiter](08-security-design.md#abuse-prevention) runs before login
and refresh handlers. On HTTP 429 it returns plain text outside the JSON envelope.
Check the status before attempting JSON decoding.

Management handlers wrap response data as shown below. Most successes use `OK`.
The stats endpoint uses `SUCCESS`. Password change returns code and message only.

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
- `UNAUTHENTICATED`: token is missing, malformed, expired, or invalid.
- `PERMISSION_DENIED`: authenticated administrator is not allowed to perform the action.
- `NOT_FOUND`: requested administrator or short link does not exist, is disabled for auth, or is soft deleted.
- `CONFLICT`: custom short code already exists.
- `INTERNAL`: unexpected server-side failure.

## Authentication And Token Configuration

Administrator authentication uses a dual-token scheme:

- **Access token** — a stateless JWT signed with `Auth.Secret`. Both example
  and Compose configurations set `Auth.TokenTTLSeconds` to 86,400 (24 hours).
- **Refresh token** — an opaque 32-byte random value with a seven-day TTL.
  Redis holds the SHA-256 hash in `zl:rt:{hash}` and a per-admin index.
  Replace both client values after rotation. See [rotation limits](08-security-design.md).

Configuration fields:

- `Auth.Secret`: signing secret for access JWTs. Supply at least 32 characters.
  See [startup validation](08-security-design.md#startup-config-validation).
- `Auth.TokenTTLSeconds` sets the access token lifetime in seconds and must be positive.

Configuration rules:

- Example configuration documents the fields with non-secret placeholder values.
- Local ignored configuration stores machine-local development values.
- Real secrets must not be committed.
- Access token claims include the administrator ID and username.
- Management handlers must reject missing, malformed, expired, or invalid bearer tokens before calling business RPC methods.
- Refresh token rotation must be the only way to extend a session; access tokens cannot be renewed directly.

## Management HTTP API

### POST /admin/login

Authenticates an administrator and returns a pair of tokens.

Authentication:

- Not required.

Request:

```json
{
  "username": "admin",
  "password": "secret"
}
```

Response data:

```json
{
  "access_token": "jwt-token",
  "access_token_expires_at": "2026-06-11T07:45:00Z",
  "refresh_token": "opaque-random-token",
  "refresh_token_expires_at": "2026-06-17T07:45:00Z",
  "admin": {
    "id": 1,
    "username": "admin"
  }
}
```

Errors:

- `BAD_REQUEST` for a missing required field and `INVALID_ARGUMENT` for an empty username or password.
- `UNAUTHENTICATED` for invalid credentials or inactive administrators.
- `INTERNAL` for unexpected authentication failures.
- Plain-text `429 Too Many Requests` on shared login/refresh quota exhaustion or limiter error.

### POST /admin/refresh

Send the current refresh token in JSON. On success, save the new access and
refresh tokens. Concurrent refresh attempts are unsafe until M1.

Authentication:

- Not required (uses refresh token in body).
- Subject to `LoginRateLimitMiddleware` (10 req/min per IP).

Request:

```json
{
  "refresh_token": "opaque-random-token"
}
```

Response data:

```json
{
  "access_token": "new-jwt-token",
  "access_token_expires_at": "2026-06-11T08:00:00Z",
  "refresh_token": "new-opaque-token",
  "refresh_token_expires_at": "2026-06-17T08:00:00Z"
}
```

Errors:

- `UNAUTHENTICATED` for an invalid, expired, or already-rotated refresh token.
- Plain-text `429 Too Many Requests` on shared login/refresh quota exhaustion or limiter error.

### PATCH /admin/password

Changes the authenticated administrator's password and attempts refresh-token revocation.

Authentication:

- Required.

Request:

```json
{
  "old_password": "current-secret",
  "new_password": "new-secret"
}
```

Errors:

- HTTP 400 `BAD_REQUEST` for a missing required field and `INVALID_ARGUMENT` for an empty password.
- HTTP 401 `UNAUTHENTICATED` for a missing or invalid access JWT, inactive administrator
  or incorrect old password. This status alone cannot identify an expired access JWT.
- HTTP 404 `NOT_FOUND` if the administrator lookup fails.

Notes:

- Existing access JWTs remain valid until expiry.
- Revocation errors are logged after password change. A successful response
  does not establish that every refresh session was removed.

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
- `NOT_FOUND` for a missing or inactive administrator.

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

Verifies the old password, hashes the new password with bcrypt, and updates `admin_user.password_hash`.

Input:

- `admin_id`
- `old_password`
- `new_password`

Errors:

- `InvalidArgument` for an empty old or new password.
- `Unauthenticated` for an inactive administrator or incorrect old password.
- `NotFound` when the administrator lookup fails.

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

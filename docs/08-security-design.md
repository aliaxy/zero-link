# Security Design

## Trust Boundaries

- Public redirect requests are untrusted.
- Management UI and management API requests are untrusted until authenticated.
- Internal RPC calls are trusted only within the configured deployment network.
- MySQL and Redis contain sensitive operational data and must not be exposed publicly.
- Reverse proxy headers are untrusted unless the proxy is explicitly configured as trusted.

## Authentication

- Administrators authenticate with username and password.
- Passwords are stored using bcrypt (`bcrypt.DefaultCost`).
- Login returns `data.access_token` and `data.refresh_token` with expiry timestamps.
  The API validates access JWTs locally. Both committed configurations set
  `Auth.TokenTTLSeconds` to 86,400 seconds. Changing a password leaves issued JWTs
  valid until expiry.
- Redis stores refresh hashes with a seven-day TTL. [Rotation](../services/link-api/internal/auth/refreshtoken.go)
  reads the old hash, removes it and issues a replacement in separate operations.
  A sequential replay normally fails. Two concurrent requests can both read the
  original value before deletion. Redis errors can surface as a 401.
- [Password change](../services/link-api/internal/logic/admin/changepasswordlogic.go)
  calls `RevokeAll` after updating the password. Revocation errors are logged and
  the handler still reports password-change success.
- M1 covers rotation, revocation and the [SPA](../web/admin/src/stores/auth.js),
  which still reads `data.token`. Use the [manual HTTP flow](../tests/httpyac/README.md)
  to validate the current backend.

## Startup Config Validation

The [API](../services/link-api/link.go) and [RPC](../services/link-rpc/link.go)
load configuration with `conf.MustLoad`. Missing sections and type errors retain the
loader's diagnostics. After loading, [MustValidate](../services/link-api/pkg/configvalidator/configvalidator.go)
checks the struct tags before either service initializes dependencies or opens listeners.
A failed tag check uses `logx.Error` to write one JSON error to stderr, then exits with
status 1. The message names the rejected fields, for example `invalid config: Auth.Secret`.
It omits configuration values and the stack trace.

- Set `Auth.Secret` to a unique random secret of at least 32 characters.
- Set `Auth.TokenTTLSeconds` to a positive number of seconds.
- Supply a nonempty private `Analytics.IPSalt` for link-rpc.
- Keep both API rate limits positive. The same validator enforces their existing tags.

Replace example values even if they satisfy the checks. Passing validation cannot prove
that a key is private or randomly generated. See the [startup regression test](12-testing-strategy.md#startup-validation).

## Authorization

- All management endpoints except login and refresh require an access JWT.
- Public redirect endpoints do not require login.
- Future multi-admin support should add explicit role checks before adding new administrator operations.

## Input Safety

### URL Validation

- Only `http` and `https` schemes are allowed.
- Empty hosts are rejected.
- Dangerous schemes such as `javascript`, `file`, and `data` are rejected.
- Domain filtering remains a roadmap item.

### Short-Code Validation

- Use an allowlist of characters: letters, digits, hyphen, and underscore.
- Enforce minimum and maximum length.
- Reject reserved words such as `admin`, `api`, `healthz`, `readyz`, `metrics`, and `static`.
- Treat codes case-sensitively only if documented; otherwise normalize consistently.

### Pagination

- Enforce a maximum `page_size`.
- Reject negative page values.

## Abuse Prevention

- Per-admin link creation quotas remain a proposal.
- The supplied configurations allow 20 redirects per second per IP
  (`rl:redirect:ip:{ip}`).
- `POST /admin/login` and `POST /admin/refresh` share a separate quota of
  10 requests per minute per IP (`rl:login:ip:{ip}`).
- Both quotas use the [same middleware](../services/link-api/internal/middleware/ipratelimitmiddleware.go).
  It returns plain-text HTTP 429 on quota rejection or a Redis error.
  See the [M2 risks](21-m0-verification.md#known-limitations).
- [Client IP extraction](../services/link-api/pkg/httputil/ip.go) uses the first
  `X-Forwarded-For` value only when the direct peer is trusted. Otherwise it
  uses the peer address. Configure trusted proxies to sanitize incoming headers.
- Consider bot detection later if analytics quality becomes important.
- Avoid negative-cache poisoning by keeping missing-link caches short if introduced.
- Cleanup retains archived codes in `reserved_code`. Custom creation checks
  reservations. The generated-code path lacks this check. M2 covers both paths.

## Logging Safety

Current redirect logs can contain full destination URLs. Treat logs as private and
redact them before sharing. Review output against these requirements.

- Do not log plaintext passwords.
- Do not log complete tokens.
- Do not log full IP addresses by default.
- Keep stable log messages low-cardinality; attach IDs and codes as structured fields.
- Avoid logging full original URLs if they may contain sensitive query parameters.

## Web Security

- Management UI should use HttpOnly and SameSite cookies if cookie-based auth is chosen.
- Set basic security headers for browser routes.
- Do not rely on client-side authorization.
- Escape all rendered user-controlled text.

## Dependency Safety

- Prefer standard library and go-zero primitives when adequate.
- Add dependencies only when they remove real complexity.
- Keep source and shipped Go binary scans blocking in [CI](adr/0004-github-actions.md).

## Open Redirect Consideration

This product intentionally redirects to administrator-provided URLs. The defense is not to prohibit all external
redirects, but to authenticate creation, validate URL schemes, optionally deny risky domains, and clearly separate
public redirect behavior from management auth flows.

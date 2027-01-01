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
- [Login and rotation](06-api-design.md#management-http-api) return a session-bound
  access JWT and set an opaque cookie. The API generates 32 random bytes per
  credential and passes only its SHA-256 digest to the session RPCs. MySQL
  retains consumed digests to detect replay. A second use revokes that login.
- The API checks JWT signatures, expiry and session identity. The RPC checks the
  active owner and session on the primary. Logout revokes one login. Password
  change revokes all of the owner's sessions in the password transaction.
- Only authenticated foreground requests advance the idle deadline. The activity
  header is a client hint. It cannot move the absolute deadline. Equality with
  either deadline ends the session.
- The [SPA](../web/admin/README.md#sessions) keeps the access JWT in memory.
  Web Locks serialize cookie changes. A non-secret marker identifies each login
  and rotation. Peers discard stale broadcasts. A pending logout takes precedence
  over restoration and new logins. The browser reserves space
  for the session marker and independent password and logout flags at startup. Do not clear site data to
  resolve an unconfirmed logout. Reconnect to finish revocation.
- Preserve the API's `Date` header. The SPA allows for response latency and
  whole-second precision, so it may lock early on slow connections. Server
  checks remain authoritative. See [deadline verification](23-m1-verification.md#browser-observations).
- A link write that returns 503 may already have committed. Check the current
  state before resubmitting. Only a known pre-consumption failure permits
  another refresh attempt. Keep mixed versions out of deployment.

## Startup Config Validation

The [API](../services/link-api/link.go) and [RPC](../services/link-rpc/link.go)
load configuration with `conf.MustLoad`. Missing sections and type errors retain the
loader's diagnostics. After loading, [MustValidate](../services/link-api/pkg/configvalidator/configvalidator.go)
checks the struct tags and origin profile before either service initializes dependencies or opens listeners.
A failed validation check uses `logx.Error` to write one JSON error to stderr, then exits with
status 1. The message names the rejected fields, for example `invalid config: Auth.Secret`.
It omits configuration values and the stack trace.

- Set `Auth.Secret` to a unique random secret of at least 32 characters.
- The examples set `Auth.TokenTTLSeconds` to 900 and RPC `Session.IdleSeconds`
  and `Session.AbsoluteSeconds` to 1800 and 28800. Use positive durations that
  fit a Go duration. Idle must not exceed absolute. JWT expiry is capped at the
  earlier session deadline.
- Use a single HTTPS origin without a path, credentials, query or fragment for
  `Auth.PublicOrigin`. Set `Auth.AllowInsecureLoopback` to false. Only local
  HTTP profiles on localhost or a loopback address may set it to true.
- Set `Auth.CookiePath` to `/api/admin` through the proxy or `/admin` for direct clients.
- Supply a nonempty private `Analytics.IPSalt` for link-rpc.
- Keep both API rate limits positive. The same validator enforces their existing tags.

Replace example values even if they satisfy the checks. Passing validation cannot prove
that a key is private or randomly generated. See the [startup regression test](12-testing-strategy.md#startup-validation).

## Authorization

- All management endpoints except login, refresh and logout require an access JWT.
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
- The login and refresh limiter returns JSON 429 for a quota denial and 503
  for Redis failures. Logout and password revocation use MySQL independently.
  The public redirect limiter still returns plain-text 429 for either failure.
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

- Require exact Origin and `X-Zero-Link-CSRF: 1` on the three cookie endpoints.
  Use a same-origin proxy. The host-only cookie uses HttpOnly, SameSite=Strict
  and Secure in production. The API grants no cross-origin credentials.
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

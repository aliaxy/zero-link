# Implementation Plan

## Goal

This document records the original Stages 1–9 and subsequent hardening.
Earlier acceptance criteria describe the scope at delivery. See the
[evolution plan](19-evolution-implementation-plan.md) and [M0 verification](21-m0-verification.md)
for current checks, known gaps and next steps.

## Source Documents

This plan is derived from:

- `docs/00-project-overview.md`
- `docs/03-system-architecture.md`
- `docs/04-storage-design.md`
- `docs/06-api-design.md`
- `docs/10-local-development.md`
- `docs/12-testing-strategy.md`
- `docs/14-milestones.md`
- `docs/17-git-workflow.md`
- `AGENTS.md`

## Stage History

Stage 6 delivered a separate management UI. The original login flow expects
`data.token`. The later dual-token API broke browser session setup, tracked in M1.
The Stage 6 implementation included the following features.

- Vue 3 + Vite + Element Plus admin SPA under `web/admin/`.
- Apple HIG aesthetic: frosted glass sidebar, system blue accent, Geist Variable font.
- Login page with JWT stored in localStorage; 401 auto-redirect via axios interceptor.
- Links list with keyword search, status filter, row-click to detail, and action buttons.
- Link create/edit via `LinkFormDrawer` with client-side validation (URL format, code pattern, reserved words).
- Link detail view with copy short URL and navigate to stats.
- Stats view with ECharts dual-axis PV/UV line chart, summary cards, date range picker, and data table.
- CORS middleware in `link-api` applied globally via `server.Use()` with configurable `AllowOrigins`.
- Vite dev proxy: `/api/*` strips prefix and forwards to `link-api`; `/:code` regex proxy forwards short link codes to
  `link-api` for redirect.
- Makefile targets: `web-install`, `web-dev`, `web-build`, `web-preview`.
- `web/admin/.env.example` documents `VITE_API_BASE_URL`, `VITE_API_TARGET`, `VITE_SHORT_LINK_BASE`.

Stage 1 is complete. The repository foundation includes:

- Go module `github.com/aliaxy/zero-link`.
- Local dependency Compose file at `deploy/docker-compose.infra.yml`.
- Example configuration files under `etc/`.
- Reserved directories for services and future admin UI.
- Stage 3 foundation migrations under `migrations/`.
- Make targets for local infrastructure, service runs, tests, formatting, and linting.

Stage 2 is complete. The transport skeleton includes:

- go-zero API service under `services/link-api/`.
- go-zero RPC service under `services/link-rpc/`.
- Health endpoints `GET /healthz` and `GET /readyz`.
- RPC readiness method `HealthService.Check`.
- API readiness logic that calls the RPC readiness method.
- RPC readiness logic that validates configured MySQL and Redis endpoints with simple connectivity checks.

Stage 5 analytics is complete. The implementation includes:

- `visit_event` and `link_daily_stat` MySQL tables under `migrations/000002_stage5_analytics`.
- `VisitEventModel` and `LinkDailyStatModel` (goctl-generated plain sqlx models, no Redis cache).
- `RecordVisit` RPC: IP hashing (HMAC-SHA256 + salt), device detection, visit event insert, daily PV upsert.
- `GetLinkStats` RPC: date range validation (default 30 days, max 90 days), daily stat query.
- The original `AnalyticsMiddleware` (`24d782b`) started one goroutine after each
  302 and used a three-second context for `RecordVisit`. Stage C later replaced
  that dispatch mechanism with a bounded worker pool.
- `GET /admin/links/{id}/stats` endpoint returning daily PV/UV in standard envelope.
- `Analytics.IPSalt` config in `link-rpc` only; never exposed to `link-api`.

Stage 4 redirect and cache is complete. The implementation includes:

- `ResolveShortLink` RPC with goctl two-level Redis cached model (`FindOneByCode`).
- `CacheRedis` config wired to `AdminUserModel` and `ShortLinkModel`.
- `ErrPermissionDenied` and `ErrGone` domain errors mapped to gRPC `PermissionDenied` and `FailedPrecondition`.
- Cache invalidation on `Update` and `SoftDelete` via goctl `ExecCtx` with id and code keys.
- `GET /{code}` route returning 302/404/403/410 without JSON envelope.

Stage 3 backend management is complete. The implementation includes:

- API contracts and handlers for administrator login, profile, and short-link management.
- RPC contracts and logic for administrator authentication and short-link management.
- JWT creation and validation in `link-api`.
- Bearer-token middleware for protected management routes.
- Stable API response envelopes for success and error responses.
- Domain validation for administrator status, URLs, short codes, expiration, pagination, and status values.
- 6-character base62 automatic short-code generation using `crypto/rand`.
- Custom short-code validation for 3-32 characters containing ASCII letters, digits, `_`, and `-`.
- Duplicate custom short-code conflict handling.
- Soft delete through `deleted_at`.
- Local HTTP smoke request assets under `tests/httpyac/`.

## Stage 3 Scope

Included:

- Administrator login.
- Authenticated administrator profile.
- JWT creation and validation for management APIs.
- Short-link creation.
- Short-link listing.
- Short-link detail retrieval.
- Short-link mutable field updates.
- Short-link soft delete.

Excluded:

- Redirect serving through `GET /{code}`.
- Redis redirect cache lookup, backfill, or invalidation.
- Visit recording.
- Statistics APIs.
- Management UI.
- Additional migrations beyond the current administrator and short-link foundation schema.

Public contract decisions:

- JWT uses local service configuration fields `Auth.Secret` and `Auth.TokenTTLSeconds`.
- Example configuration documents placeholder auth fields; local ignored configuration stores machine-local values.
- Auto-generated short codes are 6-character base62 values generated with `crypto/rand`.
- Custom short codes must be 3-32 characters and may contain ASCII letters, digits, `_`, and `-`.
- Reserved words are rejected.
- Duplicate custom short codes return `CONFLICT`.
- The short code is immutable after creation.
- Soft delete uses `deleted_at` and hides deleted links from normal management reads.

## Implemented HTTP API

The HTTP contracts are documented in `docs/06-api-design.md` and implemented in `services/link-api/`.

- `POST /admin/login`
- `POST /admin/refresh`
- `PATCH /admin/password`
- `GET /admin/profile`
- `POST /admin/links`
- `GET /admin/links`
- `GET /admin/links/{id}`
- `PATCH /admin/links/{id}`
- `DELETE /admin/links/{id}`
- `GET /admin/links/{id}/stats`

Implementation notes:

- `GET /healthz` and `GET /readyz` remain available.
- `GET /{code}` returns 302/404/403/410 and is wrapped by `AnalyticsMiddleware`.
- All management routes except login and refresh require an access JWT.
- API logic owns HTTP parsing, response envelopes, JWT creation, and JWT validation.
- RPC logic owns credential verification, shared validation rules, and MySQL-backed business data.

## Implemented RPC API

The RPC contracts are documented in `docs/06-api-design.md` and implemented in `services/link-rpc/`.

- `AuthenticateAdmin`
- `GetAdminProfile`
- `ChangePassword`
- `CreateShortLink`
- `ListShortLinks`
- `GetShortLink`
- `UpdateShortLink`
- `DeleteShortLink`
- `ResolveShortLink`
- `RecordVisit`
- `GetLinkStats`

Implementation notes:

- The existing `Check` readiness method remains available.
- `ResolveShortLink` uses Redis cache lookup and status/expiry validation.
- `RecordVisit` hashes the raw IP server-side and inserts a `visit_event` row, then upserts `link_daily_stat`.
- `GetLinkStats` validates the date range and queries `link_daily_stat` between the given dates.
- Proto `go_package` uses an absolute import path without an explicit Go package alias.
- goctl-generated package names, client directories, and exported client identifiers are the source of truth.
- The services use generated go-zero `ServiceContext` wiring.
- No dependency injection framework is introduced.

## Generation Boundary

Stage 5 contracts have been generated. Future API or RPC contract changes must update the source contract
first, then run go-zero generation from the repository root. Do not handwrite generated go-zero service files.

API generation must use `--style gozero` to match the existing camelCase file naming convention:

```bash
goctl api go \
  --api services/link-api/api/link.api \
  --dir services/link-api \
  --style gozero
```

RPC generation command:

```bash
goctl rpc protoc services/link-rpc/proto/link/v1/link.proto \
  --go_out=services/link-rpc/pb \
  --go_opt=paths=source_relative \
  --go-grpc_out=services/link-rpc/pb \
  --go-grpc_opt=paths=source_relative \
  --zrpc_out=services/link-rpc \
  --proto_path=services/link-rpc/proto \
  -m
```

API generation should use the repository's existing go-zero API service layout and preserve current local
service configuration patterns.

## Local Smoke Flow

Use [local development](10-local-development.md) for persistent infrastructure
and [HTTP smoke requests](../tests/httpyac/README.md) for login, refresh, redirect
and statistics. The [isolated suite](12-testing-strategy.md#full-stack-integration-tests)
needs only the development toolchain and local Docker.

## Stage 5 Acceptance

Stage 5 started one goroutine per 302. The original persistence checks assumed
successful RPC and database writes. See [current accounting limits](07-analytics-design.md).

- `GET /{code}` on an active link fires a `RecordVisit` RPC call asynchronously.
- `visit_event` table receives one row per redirect.
- `link_daily_stat` row for today shows `pv: 1` after the first redirect.
- `GET /admin/links/{id}/stats` returns the daily stats in the standard envelope.
- Analytics RPC failure does not block or error the redirect response.

## Stage 6 Acceptance

These were the original criteria. Recheck them in M1 after the browser session repair.

- Administrator can log in and is redirected to the links list.
- Unauthenticated access redirects to the login page.
- Administrator can create, list, view, edit, and soft-delete short links.
- Disabled links return 403 when accessed via short URL.
- Stats view displays daily PV/UV chart and summary cards for a given date range.
- Short link codes proxy correctly to link-api (`/:code` → 302) through the Vite dev server.

## Stage 7 Progress

Stage 7 testing, observability, and security hardening is complete.

Completed:

- Reserved short codes extended to include `metrics` and `static` in `link-rpc/internal/domain/validation.go`.
- `MaxConns: 1000` and `MaxBytes: 1048576` added to `link-api` `rest.RestConf` (configuration only).
- `IPRateLimitMiddleware` on `GET /{code}`: 20 req/s per IP using go-zero `limit.PeriodLimit` backed by Redis.
- `LoginRateLimitMiddleware` on `POST /admin/login`: 10 req/min per IP, reuses `IPRateLimitMiddleware`.
- Stage 7 `ExtractClientIP` preferred the first `X-Forwarded-For` entry when
  present and otherwise used the peer address.
- Structured logging in `link-api`:
  - `loginlogic.go`: attempt, failed (with reason), success (with admin_id).
  - `authmiddleware.go`: authenticated (with admin_id and username).
  - `redirectlogic.go`: rpc failed (with code and error), resolved (with code and url).
- Structured logging in `link-rpc`:
  - `resolveshortlinklogic.go`: hit/miss/disabled/expired/error, each with code and result fields.
  - `authenticateadminlogic.go`: failed (username), success (admin_id, username).
  - `recordvisitlogic.go`: upsert daily stat failed with link_id, code, stat_date, error.
- Prometheus metrics in `link-rpc/internal/metrics/metrics.go`:
  - `zerolink_redirect_requests_total{result}` (hit/miss/disabled/expired/error).
  - `zerolink_analytics_events_total{result}` (success/error).
- Prometheus `/metrics` HTTP endpoints: link-api port 9100, link-rpc port 9101.
- Unit tests for `AnalyticsMiddleware`, `IPRateLimitMiddleware`, `LoginRateLimitMiddleware` using interface stubs and
  `go.uber.org/goleak`.
- Full-stack integration tests in `tests/integration/` covering health, auth, link CRUD, redirect
  (active/missing/disabled/expired), and analytics (RecordVisit + GetLinkStats polling). The original suite
  used development stores. See [M0-02](adr/0002-integration-runner.md) for the later isolation work.

## Stage 8 Progress

Stage 8 cache optimization and data lifecycle is complete.

Completed:

- Cuckoo filter package in `services/link-rpc/pkg/filter/` (thread-safe, wraps `github.com/seiflotfy/cuckoofilter`).
- On `NewServiceContext`: subscribe to `zl:code:created` Pub/Sub channel, batch-load all `short_link` codes into filter,
  start cleanup runner.
- `ResolveShortLink` fast path: if `CodeFilter != nil && !CodeFilter.Lookup(code)`, return `NotFound` immediately;
  `FilterRequestsTotal.Inc("miss")`.
- `CreateShortLink`: after successful insert, `CodeFilter.Insert(link.Code)` and
  `Redis.PublishCtx("zl:code:created", link.Code)`; publish failure is non-fatal.
- `CreateShortLink`: for custom codes, check `ReservedCodeModel.Exists` after `FindOneByCode` returns `ErrNotFound`;
  return `AlreadyExists` if reserved.
- Migration `000003_data_retention`: `short_link_archive` (non-auto-increment `id`) and `reserved_code` (VARCHAR primary
  key).
- `reserved_code` model generated by goctl `--style gozero`; `Exists` method added in `reservedcodemodel.go`.
- Cleanup runner: `visit_event` (90d), `short_link` soft-deleted (365d → archive → reserve), `link_daily_stat` (730d);
  all via batch deletes or per-row archival.
- New metrics: `zerolink_filter_requests_total{result}` and `zerolink_cleanup_deleted_rows_total{table}`.
- `Retention.*` and `Cuckoo.*` config sections with zero-value defaults in `NewServiceContext`.
- Unit tests: filter (basic + concurrent), runner cancellation, reserved-code conflict, filter miss/hit in resolve.

## Post-Stage-8 Quality Improvements

Completed after Stage 8 without advancing the feature stage boundary.

### Trusted proxies

After Stage 8, `8e8c988` restricted `X-Forwarded-For` handling to configured
trusted peers. See [current client IP handling](08-security-design.md#abuse-prevention).

### Startup Config Validation

- New package `services/link-api/pkg/configvalidator` wraps `go-playground/validator/v10`.
- Both services call `MustValidate` after `conf.MustLoad`. It checks struct tags
  and logs validation failures using `logx.Severef`. It can return to the caller
  after a violation. The token manager no longer validates its own configuration.
- [ADR 0002](adr/0002-integration-runner.md) records a short secret that did
  not prevent startup. See the [configuration requirements](08-security-design.md#startup-config-validation)
  and M1 follow-up.

### Error Handler Improvements

- go-zero `httpx.Parse` failures (missing required field, type mismatch, malformed JSON body) now return
  `BAD_REQUEST 400` instead of `INTERNAL 500`. Handled in `apierror.isParseError` by inspecting the error message
  strings produced by go-zero.
- gRPC `codes.Unavailable` now maps to `SERVICE_UNAVAILABLE 503` instead of `INTERNAL 500`.
- See `services/link-api/internal/apierror/error.go` for the full mapping table.

## Stage 9 Progress

Stage 9 full Docker Compose deployment is complete.

Completed:

- The API and RPC Dockerfiles build separate images. Compose uses the service
  YAML under `etc/`, environment substitution and `loc=Local` in the RPC DSN.
- The original `7e00cf8` stack ran MySQL, Redis, one-shot `migrate/migrate:v4.18.3`,
  RPC and API. RPC waited for migrations. Only API port 8080 was published.

### Later deployment and test changes

- `ff5283d` added Jaeger and published its UI on port 16686. The
  [deployment guide](11-deployment-design.md) describes all six current services.
- M0-02 (`4eb606d`) introduced the [supervised HTTP suite](adr/0002-integration-runner.md)
  with its own temporary stores and services.

## Post-Stage-9 Production Hardening

Production hardening work done after Stage 9. Each sub-stage has its own feature branch merged into main.

### Stage A: Atomic Archive And Cache Invalidation

Completed:

- `LinkArchiver.ArchiveAndReserveCode` commits the archive copy and reservation
  together. `HardDelete` then removes the original row through the cached model
  with both keys. See [retention](04-storage-design.md#data-retention-policy).

### Stage B: Dual-Token Authentication And Password Change

Completed:

- `services/link-api/internal/auth/refreshtoken.go` — `RefreshTokenIssuer` interface and
  `RefreshTokenStore` implementation.
- `POST /admin/login` response updated to include `access_token`, `access_token_expires_at`,
  `refresh_token`, `refresh_token_expires_at`.
- `POST /admin/refresh` — rotates refresh token, issues new access token; 401 on invalid token.
- `PATCH /admin/password` — changes password via `ChangePassword` RPC, then attempts `RevokeAll`.
- `ChangePassword` RPC added to `AdminService` proto and implemented in `link-rpc`.
- httpyac smoke requests updated: `token` → `accessToken`; `refreshToken` added; new requests for
  refresh and change-password flows.

### Stage C: Performance Critical Path

Completed:

- `94e9028` switched `AnalyticsMiddleware` to eight workers and a 2,000-job queue.
  `Stop()` signals shutdown without joining workers. Tests register `t.Cleanup(mw.Stop)`.
- `HasVisitedToday`: half-open range query `visited_at >= dayStart AND visited_at < dayEnd` replaces
  `date(visited_at) = ?`, enabling index seek instead of full scan.
- `loadCodesIntoFilter`: id-cursor pagination (`WHERE id > lastID ORDER BY id LIMIT batch`) replaces
  `LIMIT n OFFSET m`, eliminating O(n) offset scans.

## Next Handoff

Follow the [M0 checklist](20-m0-reproducible-baseline.md#exit-checklist) before reviewing M1.

## Git And Commit Rules

- Do not make task changes directly on `main`.
- Before creating any commit, show the intended staged changes and commit message, then wait for explicit user confirmation.
- Use Conventional Commits without emoji.

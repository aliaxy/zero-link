# Testing Strategy

## Goals

- Treat tests as executable specifications.
- Keep unit tests fast and deterministic.
- Separate integration tests from normal unit tests.
- SPA build checks compilation. Frontend Session Tests verifies session behavior without a browser.

## Unit Tests

Unit tests do not require external services.

Required Stage 3 areas:

- Password hash verification accepts the seeded bcrypt hash format and rejects invalid passwords.
- Administrator authentication rejects missing credentials, invalid credentials, and inactive administrators.
- JWT creation includes administrator ID, username, issued time, and expiration.
- JWT validation rejects missing, malformed, expired, and incorrectly signed tokens.
- Short-code generation returns 6-character base62 values from cryptographically secure randomness.
- Stage 3 required retries on generated-code conflicts. The current
  [creation path](../services/link-rpc/internal/logic/linkservice/createshortlinklogic.go)
  makes one attempt. M2 covers the gap.
- Custom short-code validation accepts 3-32 characters containing ASCII letters, digits, `_`, and `-`.
- Custom short-code validation rejects empty values, short values, long values, spaces, slashes, non-ASCII characters,
  and reserved words.
- URL validation accepts absolute `http` and `https` URLs and rejects empty, relative, unsupported-scheme, and malformed
  URLs.
- Expiration validation accepts omitted or future timestamps and rejects past timestamps.
- Status validation accepts the Stage 3 active and disabled values.
- Error-to-HTTP mapping returns stable response envelope codes.
- Management middleware rejects unauthenticated requests before business logic runs.

Implemented unit areas (Stage 4 and Stage 5):

- Redirect cache decisions.
- Redirect status decisions for missing, disabled, expired, or deleted links.
- Visit event recording and daily statistics aggregation (analytics helpers, RecordVisit, GetLinkStats).
- `AnalyticsMiddleware` triggers asynchronous `RecordVisit` after a 302 and extracts the client IP.

Implemented unit areas (Stage 7):

- `IPRateLimitMiddleware`: allowed, over-quota, limiter error, hit-quota pass-through, XFF key extraction, RemoteAddr
  fallback. Uses `rateLimiter` interface stub to avoid real Redis.
- `LoginRateLimitMiddleware`: allowed and over-quota via `IPRateLimitMiddleware` delegation.
- `AnalyticsMiddleware`: 302 triggers `RecordVisit`, 404/403 do not. Uses `goleak.VerifyTestMain` to detect goroutine leaks.
- `ExtractClientIP`: XFF header (first IP from comma-separated list), RemoteAddr fallback.

Implemented unit areas (Stage 8):

- `pkg/filter/cuckoo_test.go`: filter returns false before insert, true after insert, and passes `-race` on concurrent
  insert and lookup.
- `cleanup/runner_test.go`: `TestRunner_StartCancellation` verifies the background goroutine exits cleanly when context
  is cancelled. Uses `goleak.VerifyTestMain(m, goleak.IgnoreCurrent())` to detect leaks against go-zero framework
  goroutines.
- `linkservice/createshortlinklogic_test.go`: `TestCreateShortLink_ReservedCode_Conflict` verifies that a code absent
  from `short_link` but present in `reserved_code` returns `AlreadyExists`.
- `linkservice/resolveshortlinklogic_test.go`: `TestResolveShortLink_FilterMiss_SkipsDB` verifies that an empty filter
  returns `NotFound` without reaching the model. `TestResolveShortLink_FilterHit_ProceedsToModel` verifies that a filter
  containing the code proceeds to the model and returns the origin URL.

Implemented unit areas (Post-Stage-9 B and C):

- `logic/admin/adminlogic_test.go`: updated to use `fakeRefreshTokenStore` stub implementing `RefreshTokenIssuer`;
  assertions updated from `resp.Data.Token` to `resp.Data.AccessToken` and `resp.Data.RefreshToken`.
- `middleware/analyticsmiddleware_test.go`: `newRecordingMiddleware` accepts `*testing.T` and registers
  `t.Cleanup(mw.Stop)` to close the worker-pool channel after each test, preventing goleak from detecting leaked worker
  goroutines. This is the standard pattern when a struct owns background goroutines that must be stopped for test
  cleanup.

Deferred unit areas:

- Admin UI behavior.

## Full-Stack Integration Tests

Full-stack integration tests live under `tests/integration/` and exercise the complete HTTP → link-api → link-rpc →
MySQL/Redis chain. They are guarded by `//go:build integration` and run with:

```bash
make test-e2e
```

The suite requires a local Docker daemon. `TestMain` starts a supervisor that builds each service once and provisions
a fresh MySQL and Redis pair with repository migrations. The [runner](adr/0002-integration-runner.md)
checks the temporary configurations, starts RPC and API on separate loopback ports and waits for
HTTP 200 from `/readyz` and positive API and RPC health counters on run-specific paths. A separate supervisor
owns the services and stores. It stops API then RPC and removes the temporary directory and
stores even if the test process exits without running its deferred cleanup. Compose remains available for manual smoke tests.

Implemented scenarios:

- `GET /healthz` and `GET /readyz` return `{status:"ok"}`.
- Login returns `data.access_token` and an HttpOnly cookie. Wrong credentials yield 401 `INVALID_CREDENTIALS`.
- [Session tests](../tests/integration/session_test.go) check origin and header rejection,
  cookie rotation, concurrent reuse, logout and password revocation on a disposable owner.
- [Dependency tests](../tests/internal/testenv/session_http_test.go) use an additional
  isolated stack in `make test-integration`. Re-sign a session JWT with fixed past
  timestamps and the isolated key. Take the session table offline, restore it
  and recover with the original cookie. Stop the private Redis
  process and verify both logout and password change still revoke sessions.
- `GET /admin/profile` returns the authenticated admin's username.
- All eight protected routes, including `PATCH /admin/password`, return 401 without a token.
- Link full CRUD: create → list (link appears) → get (fields match) → update (new URL and title) → delete (deleted=true).
- `GET /admin/links/999999999` returns 404.
- `GET /{code}` on an active link returns 302 with correct `Location`.
- `GET /{code}` on a missing code returns 404.
- `GET /{code}` on a disabled link returns 403.
- `GET /{code}` on an expired link returns 410. Expiry is set via DB `UPDATE` because `ValidateExpireAt` rejects past
  timestamps through the API.
- After one or three redirects, poll the stats endpoint for up to ten seconds and require the exact PV total.
- [TestLinkLifecycle](../tests/integration/lifecycle_test.go) follows one link from login and rotation to two
  redirects and a disable. Both destinations must match. After the 403, sample daily PV and UV
  28 times over eight seconds, including a final query. Each query must finish within 300 ms.
  Fail if consecutive completions are more than 600 ms apart. Extend the range across UTC midnight.
  Require logout, cookie deletion and rejection of both JWTs after the observation.
  The [execution report](adr/0003-test-execution.md) describes what this observation establishes.
- New link with no redirects returns an empty `items` array from stats.

Use table-driven tests with named subtests.

## Historical Stage 3 integration criteria

These were the original backend acceptance scenarios. Some remain outside
the automated HTTP suite, including inactive accounts and
explicit list filters. See [current coverage](#full-stack-integration-tests)
for what runs today. The isolated runner now owns migration and seed setup.

- Apply migrations with `golang-migrate`.
- Confirm the seeded local administrator exists for smoke testing.
- Log in successfully with an active administrator.
- Reject login with an invalid password.
- Reject login for inactive administrators.
- Reject management API requests without a Bearer token.
- Reject management API requests with an invalid or expired Bearer token.
- Return the authenticated administrator profile.
- Create a short link with a generated 6-character base62 code.
- Create a short link with a valid custom code.
- Reject invalid origin URLs.
- Reject reserved short codes.
- Reject duplicate custom short codes with `CONFLICT`.
- List short links with default pagination.
- List short links with explicit `page`, `page_size`, `status`, and `keyword` filters.
- Fetch short-link details by ID.
- Update mutable short-link fields while keeping the code immutable.
- Reject update requests that attempt to change the code.
- Soft delete a short link.
- Hide soft-deleted links from normal management list and detail reads.

## Running and interpreting the suites

Run `make test` for unit tests or `make test-integration` to run them before the
store, session RPC and HTTP integration packages. No host services, local YAML, infrastructure
stack or manual migrations are required for these integration tests. A missing
Docker daemon fails setup. Use a local Docker engine with permission to create
containers and publish temporary loopback ports.

Each invocation prints a private `.cache/test-results/<suite>.<suffix>/summary.txt`.
Check the named tests, subtests and lifecycle transcript. Empty, skipped or failed
runs fail verification. Compare two separate `make test-e2e` invocations for fresh
stores. Repetition inside one test process shares setup. See the [M0 evidence](21-m0-verification.md)
and [report format](adr/0003-test-execution.md). Keep raw events private.

### Session transactions

`make test-integration` requires [TestSessionTransactions](../services/link-rpc/internal/server/adminservice/sessions_integration_test.go).
Two in-memory gRPC servers run the generated AdminService handlers against separate
single-connection pools on one disposable MySQL primary. The integration-only
[database fixture](../tests/sessiondb/sessiondb.go) delegates container ownership and
migration to the same isolated runner. The test advances a shared UTC clock without sleeps.

Recheck with the race detector from the repository root. The regular `make test-race`
target covers unit tests only.

```bash
go test -race -count=2 -tags=integration ./services/link-rpc/internal/server/adminservice
```

Verify both the returned decisions and the state observed by a subsequent request.
Two competing rotations can yield one successful response and zero surviving sessions
for that login. For logout and password change, hold the first successful response
after commit and execute the other operation before releasing it. Exercise both
commit orders. Hold a successful authorization across logout and check that the
next authorization fails. Simulate loss of a committed rotation response and
verify the replacement on the other connection. A duplicate replacement digest and a temporary constraint rejecting
revocation exercise rollback. Never apply those fixtures to a persistent database.
The session suite is separate from the HTTP-only `make test-e2e` target.

### Startup validation

Run `make test-integration` for the [startup regression](../tests/internal/testenv/startup_test.go).
The supervisor starts a valid pair with a 32-character secret, a one-second TTL and
both API quotas set to one. It verifies readiness and both health counters.
The test changes one setting at a time in private copies with separate service
and metrics ports. This exercises the compiled
binaries even when the normal [fixture writer](../tests/internal/testenv/fixtures.go)
would reject the inputs.

The original eight cases cover a 27-character API secret, an empty RPC salt and zero and negative
values for each of the TTL, redirect quota and login quota. Five more cover the cookie path,
null or insecure origin, zero idle timeout and an absolute timeout shorter than idle.
Each process must exit with
status 1, emit one field-only `logx` error on stderr, leave stdout empty and accept
no TCP probes on either port. A timeout, an unrelated startup error or a failed probe
setup cannot satisfy the assertion.
Use `make test` for the [unit tests](../services/link-api/pkg/configvalidator/configvalidator_test.go)
covering boundary values, multiple failures and redaction. The HTTP-only `make test-e2e`
target exercises a valid stack and omits the negative process cases.

## End-To-End Smoke Tests

For a manual test on a disposable instance, use the [HTTP examples](../tests/httpyac/README.md).
Check health and readiness, log in, create a link, compare its details with the
302 destination and poll stats before updating or deleting it. Use only the access
JWT as a bearer token. Use the rotated cookie and new access JWT after refresh.

The [benchmark](adr/0005-redirect-benchmark.md) uses its own profile and isolated stack.

## Milestone verification

Use the [M1 verification record](23-m1-verification.md) to repeat the seven
local jobs, the full integration suite, the isolated release rehearsal and
the browser checklist. The RPC suite checks that a non-UTC owner DATETIME
keeps its original wall time and offset while the session clock stays UTC.
The browser pass uses real cookies, tabs and isolated profiles. Keep browsers
out of CI. Count a hosted run only after checking its revision and all seven
job summaries.

## Frontend session tests

Run `make web-install-frozen`, `make web-test-session` and `make web-build`.
The [Vitest suite](../web/admin/tests/session/) runs the Pinia store and Axios
interceptors with isolated transports, clocks, locks and message queues. A barrier
releases ten expired responses in two tabs. Require one refresh, at most one
replay per query and no replayed writes. Test delayed responses and broadcasts
across login and logout, confirmed and uncertain errors, pending logout across
reloads and both expiry deadlines.

The jsdom cases exercise the Element Plus login form, password dialog, Vue
routing, storage and protected view removal. Test a rejected current password,
a single submission, late refresh messages and credential verification after
an uncertain result. The isolated HTTP `TestPasswordRevokesSessions` separately
checks both devices and login with the old and replacement passwords.
These tests cannot demonstrate browser enforcement of cookie attributes, request
origins or native cross-tab scheduling. Keep the [M1 browser rehearsal](22-m1-admin-sessions.md#local-browser-acceptance)
separate.

**Frontend Session Tests** runs independently of SPA build. The
[shared synthetic response](../tests/integration/testdata/session.json) is the login
and rotation contract. The isolated Go lifecycle checks real HTTP keys and JSON
types, rejects extra fields and checks that the refresh cookie never appears in
the payload. The [frontend contract test](../web/admin/tests/session/contract.test.js)
feeds the same shape through Axios and Pinia, including one protected query after
rotation. Keep both checks green when changing field names.

To reproduce the full session job with its evidence checks, run the following in
`devenv shell` with an unused output directory.

```bash
bash tests/ci/run.sh session .cache/ci-session
```

The [validator](../tests/ci/session-report.mjs) checks test identities, outcomes
and totals against the private Vitest JSON. It requires the mandatory scenarios
by file and full test name. Rename both together. Empty, skipped, incomplete,
failed or inconsistent reports block the job. The two-tab case records observed
counts in test metadata. Expect `expired=10 refreshes=1 query_replays=8 write_replays=0`.
Check `verified=true`, the individual exits and `phase=complete exit=0` in
`summary.txt`. A test failure still blocks the job when reporting or cleanup fails.
See the [evidence policy](adr/0004-github-actions.md#evidence).

## Documentation And Smoke Asset Checks

Documentation and smoke assets are accepted when:

- Every HTTP endpoint documents authentication, request shape, response shape, and error behavior.
- Every RPC method has a matching use case.
- JWT and IP salt configuration are documented without committing real secrets.
- Pagination defaults and maximum page size are documented.
- Short-code generation and custom-code validation rules are documented.
- Analytics date range defaults and maximum range are documented.
- HTTP smoke requests live under `tests/httpyac/`.
- `tests/httpyac/http-client.example.env.json` documents the `local` httpyac environment.
- `tests/httpyac/http-client.private.env.json` stores local passwords, bearer tokens, and generated IDs and must not be
  committed.

## Race And Leak Detection

- Run the [CI race command](adr/0004-github-actions.md#local-commands) for unit race checks and coverage.
- `AnalyticsMiddleware` tests use `go.uber.org/goleak` to verify no goroutines leak after each test.
- Any struct that owns background goroutines must expose a `Stop()` (or equivalent) method that signals
  them to exit (e.g., by closing a channel). Tests must call `t.Cleanup(obj.Stop)` immediately after
  construction so goleak does not report the workers as leaked goroutines.
- Background goroutines must have a clear exit condition (context cancellation, channel close, or timeout).

## Test Data

- Tests should generate unique short codes unless they intentionally verify conflict behavior.
- Integration tests should clean their own data.
- Tests must not depend on execution order.
- Use fixed clocks or injectable time providers for expiration and token tests.
- Do not depend on the local/dev seeded administrator outside integration and smoke-test flows.
- Do not log plaintext passwords, bearer tokens, or real secrets in test output.

## Acceptance Criteria

Before implementation is considered ready:

- Unit tests pass.
- Integration tests pass with isolated stores and no running Compose stack.
- Management scenarios cover authenticated and unauthenticated access.
- Administrator scenarios cover login, invalid credentials, inactive administrators, JWT creation, JWT validation, and
  profile retrieval.
- Short-link scenarios cover creation validation, generated codes, custom codes, duplicate code conflict, pagination,
  detail, update, immutable code, and soft delete.
- Redirect scenarios cover active, missing, disabled, and expired links.
- Analytics scenarios cover visit recording, PV upsert, stats query, date range defaults, and invalid range rejection.
- Track browser session acceptance separately in M1.

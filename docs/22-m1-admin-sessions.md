# M1 · Admin sessions

**Status** — All eight tasks passed local acceptance. The [clean run at `b722af8`](23-m1-verification.md#clean-revision)
completed M1-08. M1 remains open pending all seven hosted checks on the PR and the merged `main` push.
[M0 acceptance](21-m0-verification.md#acceptance-review) established a reproducible backend.
M1 must demonstrate a working browser session, including what happens when two requests
try to refresh it and when the owner changes the password during a refresh.

## Scope and starting evidence

One self-hosted installation has one owner. Allow multiple independent logins without a
device cap. Tabs in the same browser profile and origin share a session. Keep the public
redirect path independent of admin authentication. Defer registration, roles, device
management, a global sign-out button, third-party identity and agent credentials.
[M5](19-evolution-implementation-plan.md#delivery-sequence) owns agent identity.

| Evidence at entry                                                                                                                                                     | Consequence to reproduce on isolated fixtures                                                                                                       |
| --------------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| [M0 startup observation](21-m0-verification.md#known-limitations)                                                                                                     | The API listened after logging a 27-character secret error. Exercise the real binaries.                                                             |
| [Login](../services/link-api/internal/logic/admin/loginlogic.go) and [Pinia](../web/admin/src/stores/auth.js)                                                         | The API returns two tokens. The SPA reads `data.token`. A successful SPA build missed this mismatch.                                                |
| [Axios](../web/admin/src/api/http.js) and [admin domain](../services/link-rpc/internal/domain/admin.go)                                                               | Every 401 clears browser state. A wrong current password can also produce 401.                                                                      |
| `auth/refreshtoken.go` at M0                                                                                                                                          | Separate reads and deletes permit two consumers. Refresh currently resets a seven-day TTL.                                                          |
| [Password change](../services/link-api/internal/logic/admin/changepasswordlogic.go) and [auth middleware](../services/link-api/internal/middleware/authmiddleware.go) | MySQL can commit before Redis revocation fails. Local JWT verification can accept an old access token for up to 24 hours with the example settings. |

The startup failure was observed. Record the remaining before-state cases as code findings
until a test reproduces them. Use synthetic accounts and isolated stores for every destructive
or failure scenario. Preserve [Baseline A](benchmarks/baseline-a.md) at its original revision.

## Session contract

### One login across two tabs

1. Log in on a laptop. Return owner information, an access JWT and expiry metadata in JSON.
   Deliver the refresh credential only in a host-only HttpOnly cookie. A phone login creates
   a different session. Never persist either credential in browser storage.
2. Reload a protected page. Wait for session recovery before routing or fetching protected data.
   Recover the owner profile and return to the requested internal page. A signed-out visitor
   goes to login. Remove legacy `zl_token` and `zl_admin` values, including `"undefined"`.
3. Let both tabs encounter ten expired-token responses together. Perform one rotation for
   that batch. Replay each eligible protected query at most once. A late 401 for the previous
   token must reuse the newer result. Never resubmit a write automatically.
4. Sign out on the laptop. Both tabs lock and the next authorization attempt with either old
   credential fails. The phone continues working. A successful password change on the phone
   invalidates every existing session, including the phone's. Require a fresh login.

### Lifetime and authority

| Setting           | Configurable default | Enforcement                                                                                  |
| ----------------- | -------------------- | -------------------------------------------------------------------------------------------- |
| Access JWT        | 15 minutes           | Validate signature, identity, expiry and session ID. Bound validity by the session deadline. |
| Idle timeout      | 30 minutes           | Advance activity only for authenticated management requests caused by owner interaction.     |
| Absolute lifetime | 8 hours              | Fix the deadline at login. Rotation and activity cannot extend it.                           |

Expire at the first applicable deadline, including equality. Use server time and reject expired
sessions before updating activity. A token expiry alone permits renewal while the session lives.
Automatic restoration, refresh, background polling and failed authentication cannot keep it alive.
Classify foreground operations explicitly in the client. Treat any client activity signal as a
hint. It cannot prove human presence or move the absolute deadline. An inactive open tab must
stop displaying protected data at expiry and recheck on return.

- **API** verifies the Bearer JWT locally and asks the RPC service to authorize the session for
  each protected request. Require a matching active owner and session. Reject legacy tokens
  without a session ID. Never trust a positive cache entry for a revocation decision.
- **RPC** owns the MySQL primary reads and writes. Keep password verification, login session
  creation, rotation, revocation and account status checks consistent even if a generated
  [admin model](../services/link-rpc/internal/model/adminusermodel_gen.go) has cached old data.
  Measure the extra authorization RPC and database work separately from public redirect latency.
- **Redis** retains rate limiting and caching. Move refresh authority out of Redis. A MySQL
  transaction can commit password change and revocation together. A second authoritative store
  would require a recovery protocol for partial writes. A locally verified JWT alone would delay
  revocation until its expiry. Preserve the existing Bearer client contract for protected routes.

### Ordering and failure cases

All state changes for an owner must observe a consistent order. A candidate design locks the
owner row before the affected session and credential rows. Revalidate any password hash read
before the transaction. Never admit a login using the previous password after a concurrent change
commits. Avoid holding database locks during expensive password hashing. Prove the following
outcomes with barriers and separate database connections.

| Interleaving or failure                                               | Required outcome                                                                                                                                                                                       |
| --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Two consumers present one current refresh credential                  | At most one issues a replacement. Commit consumption and replacement together. A confirmed second use revokes that session, so even the winner can subsequently lose access.                           |
| A previously consumed credential is presented after further rotations | Reject and commit revocation of the matching session only. Preserve digest history until invalidation. An unknown value cannot revoke a session.                                                       |
| Refresh races logout or password change                               | Revocation wins at the next authorization even if an earlier response arrives late. No descendant of a revoked session can restore it.                                                                 |
| Already authorized business operation races revocation                | The operation may finish. An authorization starting after revocation commits must fail.                                                                                                                |
| Changing the password fails before commit                             | Roll back both the password update and all revocations. Verify the old password and sessions still work.                                                                                               |
| Commit or response outcome is unknown                                 | Never claim success or repeat the mutation automatically. Lock on ambiguous rotation and require login. For an ambiguous password change, explain the uncertainty and require credential verification. |
| A known transient error occurs before consumption                     | Fail closed with 503. Pause protected operations and allow explicit recovery when available. Preserve the opportunity to retry.                                                                        |
| The browser goes offline during logout                                | Hide protected state immediately. Persist only a non-secret pending-logout marker. Resolve it before recovery or another login, including after reload.                                                |
| Redis quota check fails                                               | Return 503 on the auth path. Return 429 only for a real quota denial. Exercise MySQL revocation independently of the Redis limiter. Leave public limiter behavior to M2.                               |

A replay denial must leave the session revoked even when the caller receives an error.
A transaction helper that rolls back on every returned error must commit the revocation before
mapping the decision to an authentication error. The [rotation guidance in RFC 9700](https://www.rfc-editor.org/rfc/rfc9700.html#section-4.14.2)
explains why a replay can end a legitimate session.

### HTTP and browser behavior

Keep the existing backend route prefix `/admin`. The browser uses `/api/admin` through the
[Vite proxy](../web/admin/vite.config.js) or a production HTTPS reverse proxy that strips
`/api`. Configure the public origin and cookie path explicitly for each deployment. Direct
HTTP tools must use the matching external route and cookie jar. Document how to run them
against the proxy or a direct test instance.

| Request                                    | Contract to implement                                                                                                                  |
| ------------------------------------------ | -------------------------------------------------------------------------------------------------------------------------------------- |
| `POST /admin/login`                        | Authenticate, create a new session and set the refresh cookie. Return owner, access token and expiry metadata.                         |
| `POST /admin/refresh`                      | Read only the cookie, rotate once and replace it. Return the access token and expiry metadata. Never accept a JSON refresh credential. |
| `POST /admin/logout`                       | Revoke the current session even if its access JWT has expired. Make repeated logout safe and expire the cookie at its original path.   |
| Protected queries                          | Send Bearer credentials. Only an explicit access-expired response can trigger automatic renewal and a single replay.                   |
| Protected writes including password change | Keep `PATCH /admin/password`. Never replay writes on 401, timeout or ambiguous network failure. Prompt for manual action.              |

Require the configured trusted Origin and a dedicated request header on login, refresh and
logout, including non-browser fixtures. Reject missing, null or mismatched origins before
mutation. Validate in the handler chain. CORS response headers alone cannot enforce this.
Use `Secure`, `HttpOnly`, `SameSite=Strict` and no `Domain` in production. Scope the cookie
to the external management path. Make local loopback development an explicit profile.
Never send a refresh secret in a URL, JSON response, log, trace or test artifact.
See [OWASP CSRF guidance](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)
and [session expiration guidance](https://cheatsheetseries.owasp.org/cheatsheets/Session_Management_Cheat_Sheet.html).

Use a shared in-flight promise within a tab. Across tabs, serialize login, refresh and logout with
[Web Locks](https://developer.mozilla.org/en-US/docs/Web/API/Web_Locks_API). Use
[BroadcastChannel](https://developer.mozilla.org/en-US/docs/Web/API/Broadcast_Channel_API)
to share a new short-lived access token in memory and signal logout. Track the session and
generation of outstanding operations. Recheck after acquiring the lock. Discard stale messages
and responses. Never persist tokens in the coordination mechanism. A missed broadcast must
never cause reuse of a consumed credential or overwrite a later login. Support modern browsers
with both capabilities. If either is missing, explain the limitation and block unsafe automatic renewal.

Distinguish access expiry, invalid or revoked sessions, invalid credentials, current-password
errors, quota rejection and temporary unavailability with stable machine-readable codes.
Handle initial recovery separately from the 401 interceptor. Exclude login, refresh, logout
and password errors from recursive recovery. Clear local state on terminal session loss.
Do not infer expiry from any generic 401.

## Task tracker

Use `feat/m1-admin-sessions` for all eight tasks and one PR to `main`. Follow the
[delivery workflow](19-evolution-implementation-plan.md#how-a-task-ships). Enter
`devenv shell` at the repository root. Explain, review and test each task locally.
Fix findings and review again. Create one or more approved commits per task and
record the tested revision and a sanitized evidence link when checking each row.

Preserve the six [M0 checks](adr/0004-github-actions.md#local-commands) throughout.
Add the seventh check in M1-07. Keep intermediate revisions buildable and defer
deployment until the API, SPA, examples and tests agree. New commands below are proposals.

| Done | Task                                                                 | Depends on | Local evidence                     |
| ---- | -------------------------------------------------------------------- | ---------- | ---------------------------------- |
| [x]  | [M1-01 · Startup](#m1-01-reject-invalid-configuration)               | M0         | [`1bf5d59`](#m1-01-local-results)  |
| [x]  | [M1-02 · Schema](#m1-02-review-and-migrate-session-storage)          | 01         | [`d860df3`](#m1-02-local-results)  |
| [x]  | [M1-03 · RPC](#m1-03-implement-session-transactions)                 | 02         | [`e11667e`](#m1-03-local-results)  |
| [x]  | [M1-04 · API](#m1-04-switch-the-authentication-contract)             | 03         | [`96bd9af`](#m1-04-local-results)  |
| [x]  | [M1-05 · Browser](#m1-05-coordinate-browser-sessions)                | 04         | [`918d64c`](#m1-05-local-results)  |
| [x]  | [M1-06 · Password](#m1-06-add-the-password-dialog)                   | 05         | [`c8117ed`](#m1-06-local-results)  |
| [x]  | [M1-07 · CI](#m1-07-require-frontend-session-tests)                  | 05, 06     | [`9d8e228`](#m1-07-local-results)  |
| [x]  | [M1-08 · Acceptance](#m1-08-rehearse-cutover-and-verify-the-browser) | 01–07      | [`b722af8`](#m1-08-local-results)  |

Review schema, backfill and recovery before migration work. Follow the
[repository generation rules](../AGENTS.md#go-and-go-zero-rules). This plan does not
authorize migrations, code generation, commits, deployment or changes to branch protection.
Obtain explicit instructions for migration SQL and goctl generation at the relevant task.
Keep SQL changes separate from generated code. Never handwrite generated files.

### M1-01 Reject invalid configuration

**Touch** — [API startup](../services/link-api/link.go), [RPC startup](../services/link-rpc/link.go),
[validator](../services/link-api/pkg/configvalidator/configvalidator.go),
[fixtures](../tests/internal/testenv/fixtures.go), [fixture tests](../tests/internal/testenv/stack_test.go)
and [process tests](../tests/internal/testenv/startup_test.go).

- Reject an API secret shorter than 32 characters, a nonpositive access TTL and an empty
  RPC analytics IP salt before service initialization or listening. Preserve loader errors.
  Report invalid field names without values. Keep the valid example and Compose profiles aligned.
- Build an isolated negative-test path that reaches each real binary. The normal fixture builder
  can reject bad input before the service sees it. Keep those fixture checks intact.

**Verify** — Run `make check` and `make test-integration`. Require a nonzero process exit
and no successful listener probe for each invalid case, including the 27-character reproducer.
Require a positive control for each binary. Verify teardown and sanitized errors.

**Rollback** — Correct invalid operator values first. If the validator rejects a valid
configuration, isolate the failing rule and retain the negative and positive controls.

#### M1-01 local results

**Baseline** — With only the original four process cases added to `a6c225e`, at least
one listener accepted a connection for each invalid configuration (short secret,
zero TTL, negative TTL and empty salt). Both entry points already called the shared
validator before constructing services. The fix leaves `conf.MustLoad` intact.

**Accepted at `1bf5d59`** — The [startup regression](12-testing-strategy.md#startup-validation)
also covered zero and negative values for both API quotas. All eight invalid processes
exited with status 1, emitted one field-only `logx` error on stderr and accepted no
sampled connections. The valid pair passed readiness and both health counters.
On the clean commit, `make check` passed (141 tests, 131 subtests) and
`make test-integration` passed (34 integration tests, 41 subtests). No labeled
containers remained and the volume inventory was unchanged. Pre-commit checks
also passed `make test-race`, the targeted startup race test and both Compose checks.

### M1-02 Review and migrate session storage

**Touch** — [Storage design](04-storage-design.md), [migration policy](../migrations/README.md#policy),
[ADR 0006](adr/0006-admin-session-storage.md), the [version 4 migration](../migrations/README.md#000004--admin-sessions)
and the [isolated migration test](../tests/internal/testenv/session_migration_test.go).

- Document why the MySQL primary owns validity. Specify an owner-linked session identifier,
  creation, activity, absolute expiry and revocation times. Store only unique refresh digests
  with session membership and consumption state. Index session lookup, owner revocation and
  bounded cleanup. Enforce one current refresh credential per live session.
- Plan additive tables. No transfer of Redis refresh keys, old JWTs or password hashes into
  new sessions. Define constraints, UTC precision, lock order, cleanup batches and the
  cost of keeping spent digests until a session can no longer authorize requests.
- Review down migration data loss explicitly. Never run it as routine application rollback.

**Verify** — On disposable MySQL, exercise fresh install, upgrade from the M0 schema,
down and up again. Check existing owners, links, counters and migration version. Prove
uniqueness and inspect lookup plans. Record any lock or deployment risk.

**Rollback** — Keep unused additive tables on application rollback. Only reverse the
schema after a separate review of backups, active consumers and permanent session loss.

#### M1-02 local results

**Accepted at `d860df3`** — On the clean commit, `make check` passed (141 tests,
131 subtests) and `make test-integration` passed (35 integration tests, 41 subtests).
Fresh installations created empty session tables. The [migration checks](adr/0006-admin-session-storage.md#verification)
verified clean versions 3 → 4 → 3 → 4, preserved the owner, link and daily counters,
and enforced digest and current-slot uniqueness. Both upgrades used the expected
indexes for all five lookup plans. No labeled containers remained and the volume
inventory was unchanged. Reversal was exercised only on disposable MySQL.

### M1-03 Implement session transactions

**Touch** — [AdminService](../services/link-rpc/proto/link/v1/link.proto),
[admin domain](../services/link-rpc/internal/domain/admin.go), [models](../services/link-rpc/internal/model/)
and [RPC service context](../services/link-rpc/internal/svc/servicecontext.go).

- Introduce the session operations alongside the existing service contract. Generate RPC
  bindings through the approved workflow. Reuse the [transaction pattern](../services/link-rpc/internal/model/linkarchiver.go).
  Keep raw refresh credentials at the API boundary. Pass digests to the RPC service.
  Issue a fresh unpredictable credential per rotation. Never expose a replacement before commit.
- Implement creation, validation with conditional activity update, single-use rotation,
  logout and password change with owner-wide revocation. Check affected rows and preserve
  committed replay decisions. Reject disabled owners. Ensure an old cached password cannot
  authenticate after a committed change.
- Clean expired and revoked state in bounded batches. Stop promptly on shutdown. Keep active
  digest history intact and avoid unbounded scans on requests. Expiry must work if cleanup stalls.

**Verify** — Run `make test-race` and `make test-integration` with actual MySQL transactions,
a controllable clock and independent connections. Cover the [ordering matrix](#ordering-and-failure-cases),
including stale login, rollback of an injected write failure, duplicate logout, unrelated device
survival, unknown digests and exact idle and absolute deadlines. Verify the effective state after
both competitors finish. Count successful responses separately from surviving sessions.

**Rollback** — Before cutover, revert the new RPC operations with their callers and leave the
schema in place. After cutover, use the [coordinated rollback](#cutover-and-rollback).

#### M1-03 local results

The [transaction tests](12-testing-strategy.md#session-transactions) exercise the
new AdminService RPCs on disposable MySQL. The [API credential helpers](../services/link-api/internal/auth/session.go)
retain raw credentials until the RPC confirms success. HTTP cutover remains in M1-04.

**Accepted at `e11667e`** — `make check` and `make test-race` passed (146 tests, 135
subtests). `make test-integration` passed (36 integration tests, 58 subtests).
All 17 session scenarios also passed twice under the race detector. One of two
concurrent rotations succeeded. The confirmed replay left no usable session
for that login and the independent login survived. Both delayed-response orders
passed for logout and password change. Injected write failures rolled back.
The lost-response case simulates a transport error after a real MySQL commit.
No labeled containers remained and the volume inventory was unchanged.

### M1-04 Switch the authentication contract

**Touch** — [API definition](../services/link-api/api/link.api), [auth](../services/link-api/internal/auth/),
[middleware](../services/link-api/internal/middleware/), [admin logic](../services/link-api/internal/logic/admin/),
[error mapping](../services/link-api/internal/apierror/error.go), [HTTP examples](../tests/httpyac/),
[Go integration tests](../tests/integration/), service configuration examples and deployment settings.

- Implement the [HTTP contract](#http-and-browser-behavior) and document the error codes in
  [API design](06-api-design.md). Apply new TTL defaults and validate origin, timeout and cookie
  settings. Regenerate approved API bindings. Remove the legacy Redis rotation and JSON refresh
  path. Handle current-password errors separately from access expiry on `PATCH /admin/password`.
- Update HTTP helpers, cookie jars, example variables, tests and the sanitized lifecycle verifier
  as part of M1-04. Ensure the existing redirect and analytics assertions still run. Preserve the
  earlier access-token field used by Bearer clients. Update security and operator guidance.
- Isolate Redis limiter errors from quota denials on login and refresh. Test RPC or MySQL
  failures after passing the limiter. Test Redis loss separately during logout and revocation.
  Prevent session secrets from reaching logs or test failure text.

**Verify** — Run `make check`, `make test-race`, `make test-integration` and `make test-e2e`.
Exercise valid and rejected origins, missing header, cookie attributes and deletion, legacy
credential rejection, expired access recovery, stale tokens after logout and password change,
concurrent rotation and dependency failures. Use separate accounts or fresh stacks for password
mutations. Prove public redirect requests perform no admin session lookup.

**Rollback** — Before deployment, revert dependent contract changes together. Keep mixed API and
SPA revisions out of deployment. After deployment, follow the cutover procedure.

#### M1-04 local results

**Accepted at `96bd9af`** — `make check` and `make test-race` passed
(148 tests, 137 subtests). `make test-integration` passed (41 tests, 63 subtests).
Its HTTP suite also passed separately through `make test-e2e` (19 tests, 10 subtests).
The [lifecycle](../tests/integration/lifecycle_test.go) verified cookie rotation,
two matching redirects, two visits, unchanged statistics after disable, cookie
deletion and rejection of both access tokens. The [route test](../services/link-api/internal/handler/session_routes_test.go)
resolved a public redirect with no admin client.

[Session tests](../tests/integration/session_test.go) rejected untrusted origins
and JSON refresh, advanced activity only on foreground requests and verified
revocation after replay and password change. The [fault test](../tests/internal/testenv/session_http_test.go)
used an isolated key and fixed past JWT timestamps. Hiding the session table
returned 503 without consuming the cookie. After recovery, refresh succeeded.
Stopping the private Redis process blocked login and refresh with 503 while
logout and password change still revoked their sessions.

Both Compose configurations validated. A loopback stub verified the httpyac
login, refresh and logout cookie chain. No labeled containers remained and the
volume inventory was unchanged. Browser acceptance remains in M1-08.

### M1-05 Coordinate browser sessions

**Touch** — [Pinia](../web/admin/src/stores/auth.js), [Axios](../web/admin/src/api/http.js),
[auth API](../web/admin/src/api/auth.js), [router](../web/admin/src/router/index.js),
[layout](../web/admin/src/components/AppLayout.vue), [Vite](../web/admin/vite.config.js)
and [frontend dependencies](../web/admin/package.json).

- Implement the recovery and concurrency contract in one session coordinator. Expose explicit
  restoring, signed-in, temporary failure, pending logout and signed-out states. Prevent router
  flashes and clear protected data on terminal loss. Never broadcast credentials after logout.
- Isolate browser facilities behind testable interfaces. Add Vitest with Node, and jsdom only
  where a DOM is required. Use the actual store and interceptor with fake time, transport,
  locks and message delivery. Pin compatible versions in the existing pnpm lockfile.
- Define `make web-test-session` as a proposed noninteractive command. Require tests for
  malformed login responses, stale stored values, late responses, missing browser capabilities,
  lost rotation responses and offline logout across reloads.

**Verify** — Run `make web-install-frozen`, the new session target and `make web-build`.
Synchronize ten expired responses across simulated tabs. Assert one refresh, at most one replay
per query, zero replayed writes and no loops. Delay delivery until after logout or a new login.
Exercise login errors, bad current password, 429, known transient 503 and terminal rejection.
Check that background recovery cannot extend idle time.

**Rollback** — Revert the affected UI and tests together before cutover. Never fall back to
persistent token storage or deploy a client built for a different API revision.

#### M1-05 local results

**Accepted at `918d64c`** — `make web-install-frozen`, `make web-test-session`
(73 tests in four files) and `make web-build` passed. Vite reported a main JavaScript
chunk above 500 kB. The [concurrency tests](../web/admin/tests/session/concurrency.test.js)
released ten expired responses across two simulated tabs. Eight queries each ran once
more after one shared refresh. Neither write was replayed. Late responses and missed
broadcasts could not revive a revoked session or replace a newer login.

The [recovery tests](../web/admin/tests/session/recovery.test.js) covered malformed
responses, uncertain writes and rotation, offline logout across reloads, quota errors,
dependency failures, idle activity and absolute expiry. The [login form](../web/admin/tests/session/login.test.js)
and [router](../web/admin/tests/session/routing.test.js) ran in jsdom. They verified
duplicate submission prevention, password correction, recovery before navigation,
removal of protected views and rejection of unsupported environments.

Real cookie enforcement and native cross-tab behavior remain in M1-08.

### M1-06 Add the password dialog

**Touch** — [Admin layout](../web/admin/src/components/AppLayout.vue), frontend auth API,
session coordinator and dialog tests.

- Provide current password, new password and confirmation. Reject mismatched confirmation,
  prevent double submission and clear fields on dismissal. Keep credentials out of storage,
  logs and notifications.
- Keep the current session on a wrong password. After success clear protected data in all
  local tabs, route to login and require authentication again. Other devices lose authorization
  on their next check. Explain uncertain outcomes without retrying the write.

**Verify** — Run the frontend suite and build. Verify one submission, no refresh loop,
cross-tab invalidation and a late refresh after password change. Recheck the server-side
old-password and second-device cases independently.

**Rollback** — Remove the dialog if needed while retaining the tested API revocation contract.
Do not ship an interface that silently reports an uncertain result as successful.

#### M1-06 local results

**Accepted at `c8117ed`** — `make web-install-frozen`, `make web-test-session`
(94 tests in six files) and `make web-build` passed. The same suite passed in shuffled
order with seed `9606`. Vite reported a main JavaScript chunk above 500 kB.

The [dialog tests](../web/admin/tests/session/password-dialog.test.js) exercised the
sidebar, form validation, cancellation, duplicate submission, incorrect password and
return to login in jsdom. The [session tests](../web/admin/tests/session/password.test.js)
covered delayed broadcasts, queued renewal and concurrent logout. A lost response or
unrecognized gateway error required a fresh login. The interrupted-tab test simulated
an outstanding password request by setting its flag before a concurrent service failure.

`make lint` and `make test-e2e` passed (19 HTTP tests, 10 subtests). On a disposable
account, [TestPasswordRevokesSessions](../tests/integration/session_test.go) checked
that a wrong current password preserved the cookie. A successful change expired the
cookie, invalidated both access tokens and rejected the other device's refresh.
The previous password failed to log in and the replacement succeeded.

Native browser behavior and the full cutover rehearsal remain in M1-08.

### M1-07 Require frontend session tests

**Touch** — [Workflow](../.github/workflows/ci.yml), [job selection](../tests/ci/jobs.sh),
[runner](../tests/ci/run.sh), [Makefile](../Makefile), [testing guide](12-testing-strategy.md),
[Git workflow](17-git-workflow.md), [agent guide](../AGENTS.md) and CI evidence policy.

- Add **Frontend Session Tests** as an independent seventh required check on PRs and pushes
  to `main`. Run frozen pnpm installation and the same Vitest target as local development.
  Retain Quality, Race and coverage, Service build, SPA build, Compose and Isolated E2E.
  No browser installation, Playwright dependency or browser automation in CI.
- Verify the actual API field names and the absence of refresh secrets in JSON using the same
  sanitized contract expectations in Go and JavaScript. Test the real Pinia and Axios adapters.
  Report test execution, concurrency counts, failure phase, final exit and cleanup independently.
  Make zero tests, missing mandatory scenarios, skipped-only suites and truncated output fail.
- Publish only validated counts, approved step labels, statuses, replay counts and cleanup results.
  Keep raw reports, screenshots, browser traces, passwords, cookies, tokens and private configuration
  out of artifacts. Preserve the primary failure when reporting or cleanup also fails.

**Verify** — Exercise an empty run, a simulated failed assertion and a valid report. Run `make check`,
the local job equivalents and the new session target. Confirm install, test, reporting and
teardown failures produce nonzero exits. Reserve both hosted runs for the [milestone PR](#milestone-pr).

**Rollback** — Revert a broken runner change, preserve the local command and mark this gate
incomplete until both triggers pass again. A successful SPA build alone cannot close M1.

#### M1-07 local results

**Accepted locally at `9d8e228`** — `make check` and all seven
[local CI jobs](adr/0004-github-actions.md#local-commands) passed. Every job reported
`cleanup_exit=0` and `phase=complete exit=0`. Quality and Race each ran 148 tests
and 137 subtests. Unit coverage was 27.4%. Isolated E2E passed 20 tests and 12
subtests. The [HTTP checks](../tests/integration/session_test.go) matched the
[synthetic fixture](../tests/integration/testdata/session.json) on login and rotation
and checked for both previous and replacement refresh credentials.

`make web-test-session` and the [session runner](../tests/ci/run.sh) passed 113 tests
in eight files. The [two-tab test](../web/admin/tests/session/concurrency.test.js)
recorded ten expired requests, one refresh, eight query replays and zero write replays.
Installation, test execution, report verification and cleanup all exited with zero.

The [validator](../tests/ci/session-report.mjs) rejected real Vitest output from empty,
failing and skipped-only probes, plus a truncated report. The skipped-only probe exited
zero in Vitest. [Report tests](../web/admin/tests/session/report.test.js) also rejected
missing mandatory scenarios, duplicate assertions and inconsistent counters.
[Runner tests](../tests/ci/run_test.sh) preserved test exit 23 when reporting and
cleanup also failed with 19 and 17. A local replay of the workflow summary accepted
success and rejected failures at each of the four stages.

The milestone PR and the subsequent `main` push still need independent hosted
evidence. Keep the seven-check exit item open.

### M1-08 Rehearse cutover and verify the browser

**Touch** — [Deployment](11-deployment-design.md), [development](10-local-development.md),
[security](08-security-design.md), [testing](12-testing-strategy.md), project overview,
the task tracker and a new sanitized M1 verification record.

- Rehearse upgrade, rollback and a second upgrade with isolated credentials and disposable
  services. Check both old and new sessions at every boundary. Keep real deployment separate.
- Complete one local [browser acceptance pass](#local-browser-acceptance) on the candidate.
  The automated tests prove application logic under simulation and backend behavior over HTTP.
  Only the local pass demonstrates browser cookie rules and native cross-tab interaction.
- Link revisions, setup, commands, artifacts, counts, timing, remaining defects, owners and
  rollback results. Record any extra admin authorization cost without claiming a new redirect
  baseline. Preserve the M0 record and keep Baseline B after M3.

**Verify** — On a clean checkout repeat all seven local checks, `make test-integration` and
the release rehearsal. Review the full M1 change set and record the tested revision for each
result. Check the task row when local acceptance passes. Leave the hosted exit criterion open.

**Rollback** — Withdraw incorrect acceptance claims and repeat the failed cases after repair.
Keep an earlier failure record with its revision and the corrected result.

#### M1-08 local results

**Accepted locally at `b722af8`** — The [clean run](23-m1-verification.md#clean-revision)
passed all seven local jobs and `make test-integration`. The session suite passed
120 tests without skips. Isolated E2E passed 20 tests and 12 subtests. Full
integration passed 42 tests and 66 subtests across three packages.

The [browser pass](23-m1-verification.md#browser-observations) confirmed one
refresh for two expired reads and no automatic write replay. Offline logout,
session revocation after a password change and both deadlines passed.
The [release rehearsal](23-m1-verification.md#release-rehearsal)
covered upgrade from `adddd72`, rollback, restart and re-upgrade. All four
retired credential pairs failed after the second upgrade and restart. Docker
container and volume inventories matched their starting state.

## Milestone PR

After M1-01 through M1-08 pass local review and verification, follow the
[PR procedure](17-git-workflow.md#milestone-pull-requests). With authorization, push
`feat/m1-admin-sessions` and open one PR. Include the task-to-commit mapping and sanitized
local evidence. Verify all seven jobs on the PR. Review any fixes, repeat affected local
checks and verify the updated PR before merging.

After an approved Rebase and merge, verify the merged content and all seven jobs on the
new `main` push. Report both run links, tested revisions and the merged SHA in the final
acceptance summary to the user. The committed record covers local acceptance. Complete
the hosted criterion in that summary without opening a second PR for the run links.
Close M1 only when the full [exit checklist](#exit-checklist) is satisfied.
Clean up the local and remote branches after successful verification and authorization.

## Cutover and rollback

Schedule a short maintenance window. Use unique environment-scoped credentials. Review the
[deployment layout](11-deployment-design.md) and verify ownership of the database and Redis
namespace before touching any persistent state.

1. Apply reviewed additive tables first. Confirm backups, migration version, owner data,
   client compatibility and a rehearsed fallback. Keep the new session path inactive until ready.
2. Stop old authentication writers and drain in-flight operations. Rotate the JWT signing secret.
   Ensure the old Redis refresh keys under `zl:rt:`, including user indexes, cannot be accepted
   after a restart. Inspect the namespace independently of the old per-user index. Isolate or
   purge only verified legacy session data. Never flush a shared Redis database.
3. Deploy RPC, API, SPA and the same-origin proxy as one compatible set. Check trusted origin,
   external cookie path, HTTPS, redaction, startup validation and old-credential rejection.
   Test the public redirect path and fresh owner login before ending maintenance.
4. For rollback, stop new writers. Invalidate sessions issued by the new version in MySQL,
   retain additive tables and use another fresh signing secret for the old version. Confirm
   that neither persisted Redis data nor a restored snapshot can resurrect old credentials.
   Do not restore a previous signing secret or overwrite newer passwords with a stale backup.
5. Verify both generations of access and refresh credentials fail, including after restart and
   re-upgrade. If this cannot be demonstrated, keep management access closed. Rolling back to
   `adddd72` restores the earlier HTTP capability and its known SPA login defect.

## Local browser acceptance

Run once at milestone exit with the built SPA, real services, disposable stores, a trusted
same-origin test proxy and clean, isolated browser profiles. Use a short test TTL and a
production-like HTTPS path. Keep development credentials and everyday browser profiles out
of the run. Record the revision, browser version, configuration class, observations and
sanitized counts. Do not save token values, screenshots or request bodies.

| Step                                                              | Expected evidence                                                                                                                                      |
| ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Log in, open the protected list and reload                        | Correct owner and list restored. Cookie attributes and path match the external URL. No persistent token values or legacy keys.                         |
| Open another tab and a second isolated profile                    | The tabs share a session. The independent profile has a separate login.                                                                                |
| Let access expire and request data in both tabs                   | One coordinated refresh for an overlapping batch, successful reads, no spurious replay revocation. Compare with the deterministic ten-request CI case. |
| Try an expired write and a wrong current password                 | No duplicate write, no password-error refresh loop and actionable feedback.                                                                            |
| Disconnect, sign out and reload, then reconnect                   | Protected content stays hidden. Pending logout completes before recovery. The other profile remains authorized.                                        |
| Sign in again and change the password                             | All tabs return to login. Both profiles lose access at the next check. The old password fails and the new one succeeds.                                |
| Reach idle and absolute deadlines with shortened fixture settings | Background activity cannot extend idle time. Foreground activity cannot extend the hard deadline.                                                      |

## Exit checklist

Attach a revision and a sanitized evidence link to every item. Keep simulation results,
real backend results and manual browser observations separate.

- [x] API and RPC reject invalid configuration before listening and pass [valid controls at `1bf5d59`](#m1-01-local-results).
- [x] The reviewed schema survives [install, upgrade and reversal at `d860df3`](#m1-02-local-results) on disposable data.
- [x] [Concurrent refresh at `e11667e`](#m1-03-local-results) yields at most one issuance. Confirmed replay ends only its session.
- [x] [Login, refresh, logout and password races at `e11667e`](#m1-03-local-results) preserve revocation and owner status.
- [x] [HTTP verification at `96bd9af`](#m1-04-local-results) covers cookies, origins, legacy rejection and expiry.
- [x] [Dependency and network failures](23-m1-verification.md#failure-handling) had distinct outcomes at `b722af8`.
- [x] [Ten expired responses at `918d64c`](#m1-05-local-results) caused one refresh, one retry per query and no write retries.
- [ ] All seven checks pass for a real PR and its main push with verified execution and sanitized reports.
- [x] [Chrome at `b722af8`](23-m1-verification.md#browser-observations) covered recovery, tabs, independent sessions, offline logout and password change.
- [x] [Upgrade, rollback, restart and re-upgrade at `b722af8`](23-m1-verification.md#release-rehearsal) rejected retired credentials.
- [x] [Operator](11-deployment-design.md#session-cutover) and [developer instructions](10-local-development.md#session-settings) match `b722af8`. See [follow-up ownership](23-m1-verification.md#review-and-retests).

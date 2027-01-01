# zero-link optimization and agent evolution

**Design notes** · Original code review at `06603c4` · One developer

See the [implementation plan](19-evolution-implementation-plan.md) for agreed sequencing and the
[M0 task list](20-m0-reproducible-baseline.md) for the first milestone.
The [M1 plan](22-m1-admin-sessions.md) records the session decisions. Later milestones remain
open until their design reviews. Numerical targets below are acceptance criteria or proposed
experiments. See [Baseline A](benchmarks/baseline-a.md) for the first measured workload.

## Goal and agent demo

Make zero-link a credible Go backend project that an agent can use to answer a real question.

> Compare the links for email, the community post and the newsletter over the last seven complete UTC days against the
> preceding seven. Which gained the most recorded visits? Can we tell why?

The administrator creates one link per channel. An external agent reads aggregate statistics through MCP, reports the
absolute and relative changes, identifies missing evidence and cites the link IDs and dates. The demo ends with a denied
request to disable a link. An optional release after the agent demo adds controlled creation.

One recorded redirect is evidence of an HTTP 302. It cannot prove a destination loaded, a human clicked, a purchase
occurred or a particular channel caused a change. Use synthetic data for the public demo.

## M0 · Establish the baseline

At the planning revision, the [integration suite](../tests/integration/suite_test.go) can select development stores.
[RPC startup](../services/link-rpc/internal/svc/servicecontext.go) loads short codes and starts retention work.
Isolate both stores before reproducing failures. The expanded M0 scope supersedes the original time estimates.

1. Use fresh MySQL and Redis containers per suite, apply the repository migrations, then run compiled RPC and API
   processes. Reserve Compose for development and deployment.
2. Reproduce configuration and [login fixture](../tests/integration/helpers_test.go) failures inside that environment.
   Keep production validation intact and assert both login tokens.
3. Exercise one link through two redirects and a disabled response. Verify the destination and observe daily statistics
   through the HTTP API. Run the suite twice from independent clean starts.
4. Add GitHub Actions for quality checks, builds and isolated integration tests. Capture Baseline A with one fixed-rate
   hot-code run and retain the exact revision, configuration and anomalies.
5. Reconcile operator and test documentation with the measured behavior. Keep browser recovery in M1.

The [M0 exit checklist](20-m0-reproducible-baseline.md#exit-checklist) defines the required evidence.
The [isolated runner](adr/0002-integration-runner.md) now provisions its own stores and applies migrations.

## M1 · Restore the browser session flow

The [M1 session plan](22-m1-admin-sessions.md) supersedes the earlier proposal to keep refresh
tokens in memory and require login after reload. It also moves refresh authority from Redis
to the same MySQL primary that stores the password. These are planned changes.
See [M0 findings](21-m0-verification.md#known-limitations) for current behavior.

- Fail startup before listening on invalid API secret length, access TTL or RPC analytics salt.
- Keep the access JWT in memory and use a same-origin HttpOnly refresh cookie. Recover after
  reload, coordinate tabs and limit automatic replay to one retry per eligible protected query.
- Validate sessions through RPC. Rotate a refresh credential once, revoke the matching session
  on confirmed replay and invalidate all sessions in the password change transaction.
  Keep Redis for caching and quotas. Distinguish quota errors from authentication dependency failures.

**Exit evidence** — [Seven CI checks](22-m1-admin-sessions.md#m1-07-require-frontend-session-tests)
include simulated frontend concurrency and real backend tests. Require one refresh for ten simultaneous
access-expired responses, at most one issuance per refresh credential and no surviving session after
successful revocation. Verify recovery and cross-tab behavior in a separate
[local browser pass](22-m1-admin-sessions.md#local-browser-acceptance). Rehearse rollback without
reviving earlier credentials.

## M2 · Make code ownership and resolution predictable

### M2a · One code namespace

The [generator](../services/link-rpc/internal/domain/validation.go) uses six Base62 characters. The
[initial schema](../migrations/000001_stage3_initial_schema.up.sql) uses case-insensitive comparison. The filter and
cache use exact bytes. [Creation](../services/link-rpc/internal/logic/linkservice/createshortlinklogic.go) checks
archived reservations only for custom codes.

- Propose exact, case-sensitive matching for Base62. Inventory existing records, reserved routes, archived codes and
  known case variants before approving the change. Document how previously shared variants will behave. If compatibility
  requires case-insensitive links, normalize consistently and choose a matching alphabet instead.
- Use one authoritative unique claim for every issued code, including generated codes. A possible design is to extend
  the reservation concept to all codes, backfill active, deleted and archived ownership, then claim and create in one
  transaction. Apply route exclusions to both paths. Preserve claims after deletion.
- Retry only generated collisions, initially up to five attempts. Custom conflicts return 409. Distinguish exhaustion
  from storage failures. Test collisions with deterministic candidates.
- Rehearse changes on a copy. Pause creation during cutover, compare row counts and sample lookups, invalidate old code
  and ID cache keys, and rebuild local filters before re-enabling traffic. Retain a restore point. Once case variants
  coexist, reverting to a case-insensitive index requires explicit reconciliation.

**Exit evidence** — Concurrent claims for one custom code produce one owner. Generated collisions retry or fail within
the cap. Reserved routes and historical codes cannot be reissued. Verify mixed case across SQL, Redis, both RPC
processes and restart. Interrupt [cleanup](../services/link-rpc/internal/cleanup/shortlinks.go) after archive and
reservation but before hard delete, then rerun without duplication or stale cached redirects.

### M2b · A filter miss must not hide a committed link

Today [resolution](../services/link-rpc/internal/logic/linkservice/resolveshortlinklogic.go) returns immediately on a
filter miss. [Startup loading and subscription](../services/link-rpc/internal/svc/servicecontext.go) cannot prove every
code reached every process. A silently missed publication can leave one instance stale indefinitely.

1. Establish a correct reference path by bypassing the negative shortcut. Use bounded request rates, coalesced lookups
   and measured negative caching. Check the create-after-miss case explicitly. Keep Pub/Sub as a hint while measuring
   whether the filter still earns its cost.
2. Test two RPC processes against shared stores. Drop one creation notification, fail a batch load and force insert
   failure with a tiny filter. After successful creation both processes must resolve the exact code. Exercise warm-cache
   edit, disable, delete and expiration as well.
3. Compare database reads and redirect latency on random misses. Keep the shortcut disabled unless a later design can
   demonstrate complete membership at decision time. A periodic rebuild alone leaves a correctness window.
4. Distinguish quota rejection (429) from dependency unavailability (proposed 503).
   [IP limiting](../services/link-api/internal/middleware/ipratelimitmiddleware.go) currently conflates them. Separate
   cold cache, failed invalidation and an unreachable Redis instance. Define bounded timeouts, a repair path for
   invalidation failures and a stale-read budget before rollout.

**Exit evidence** — Zero false 404s for committed active links in the fault suite, expected 302/403/404/410 outcomes,
and no stale destination after an acknowledged invalidation in the test matrix. If a store is unavailable, return an
explicit failure within the configured deadline. Record database load and unresolved consistency windows.

## M3 · Make analytics trustworthy enough to explain

| Question                | Proposed rule                                                                         | Verification                                                                                                                                                                 |
| ----------------------- | ------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| What is PV?             | One committed visit event for a 302. Retain best-effort delivery and disclose losses. | Non-302 outcomes produce no events. Compare recorded PV with completed redirects after drain.                                                                                |
| What is daily UV?       | One IP hash per link per UTC date. This is an approximation of visitors.              | 100 concurrent accepted visits with one hash give 100 PV and 1 UV. Two distinct hashes give 2 UV.                                                                            |
| What does a range mean? | Inclusive UTC dates, 30 days by default and at most 90.                               | Cover midnight, month boundaries, exactly 90 and 91 days. Fix the extra inclusive day in [range parsing](../services/link-rpc/internal/logic/analyticsservice/analytics.go). |
| Can daily UV be summed? | Label the sum as visitor-days or show daily values only.                              | The same hash on two dates has one UV each day. The [stats view](../web/admin/src/views/LinkStatsView.vue) and agent must never call that two distinct people.               |

**Database work.** Replace [check-then-insert](../services/link-rpc/internal/logic/analyticsservice/recordvisitlogic.go)
with a unique claim on link, UTC day and IP hash. Within one MySQL transaction insert the event, determine whether the
claim is new and increment the daily counters. Roll back all three on failure. Bound deduplication retention by the
supported late-arrival window. Backfill the current day before cutover. Reconcile retained days from events and flag
older totals that cannot be verified. Add event IDs before enabling retries that could double-count PV.

**Worker lifecycle.** Keep the
[8 workers and 2,000-slot queue](../services/link-api/internal/middleware/analyticsmiddleware.go) as the initial
control. Stop accepting new work, wait for producers, close once and wait for workers up to a deadline. Count dropped,
failed, timed-out and unfinished jobs separately. A timeout can have an unknown commit outcome. Reconcile against MySQL
after drain. Exercise shutdown under load with the race detector.

**Decision.** Keep the in-memory queue while the demo can tolerate disclosed loss. If representative traffic loses
events beyond the agreed budget, evaluate a durable stream with retry deduplication and replay. A durable stream alone
cannot guarantee a record for every 302.

## M4 · Measure the bottleneck

First repeat the [M0 fixed-rate control](20-m0-reproducible-baseline.md#baseline-a-protocol) at the same offered load
before and after changes. Separate the cost of correctness fixes from individual optimizations using the
[four comparison points](19-evolution-implementation-plan.md#performance-comparisons).

For the additional M4 concurrency sweep, use a fixed seed, 10,000 synthetic links, concurrency 1/16/64, 30 seconds of
warm-up and three 60-second measurements per selected point. Report this sweep separately from the fixed-rate run.
Disable redirect following. Check status **and** Location. Document the
[default per-IP limit](../etc/link-api.example.yaml) and run quota tests separately from capacity tests with an isolated
benchmark configuration.

| Workload                                       | Observe                                                   | Question                                       |
| ---------------------------------------------- | --------------------------------------------------------- | ---------------------------------------------- |
| One hot code, then uniformly distributed codes | Correct 302/s, p50/p95/p99, CPU, Redis and SQL operations | Where does cache locality matter?              |
| Cold start and 90% random misses               | False 404s, SQL reads/s, latency by outcome               | What does removing the filter shortcut cost?   |
| Warm reads during edit, disable and create     | Stale responses and time to convergence on each instance  | Which consistency assumptions hold?            |
| Slow analytics and a burst                     | Queue depth, losses, worker count, DB lock waits, p99     | Does one hot daily row limit throughput?       |
| Quota exceeded, Redis unavailable, RPC restart | 429/503/other errors, recovery time, traces               | Can operators identify the failing dependency? |

Use the existing [API metrics](../services/link-api/internal/metrics/metrics.go),
[RPC metrics](../services/link-rpc/internal/metrics/metrics.go) and traces. Add missing measurements. A filter hit is
not a Redis hit. Remove full destination URLs from logs, avoid link IDs in metric labels and keep high-cardinality
detail in redacted traces.

**Exit evidence** — Keep raw runs in local or CI artifacts. Publish a sanitized before/after table with spread, one
redacted trace and a bottleneck explanation. Repeat after changing one variable. For the chosen steady load require
correct destinations, no unexpected errors and no queue drops. Investigate a median p99 regression over 10% at equal
offered load. Recheck the same workload with MCP disabled and with concurrent analytics reads in M5. Report overload
separately. Set any absolute latency or QPS goal only after the control run.

## M5 · Ship a read-only MCP adapter

### Request paths

| Caller        | Path                                                                                      | Responsibility                                                                    |
| ------------- | ----------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- |
| Visitor       | Browser → link-api → link-rpc → Redis / MySQL                                             | Resolve and redirect independently of MCP, model availability or approval storage |
| Administrator | Vue → existing admin routes → link-rpc                                                    | Manage links under the existing administrator identity                            |
| Agent         | External MCP host → local link-mcp over stdio → restricted link-api operations → link-rpc | Discover tools, read authorized data and explain results                          |

Keep the first adapter local. Use the
[MCP transport guidance](https://modelcontextprotocol.io/specification/latest/basic/transports) and
[authorization guidance](https://modelcontextprotocol.io/specification/latest/basic/authorization) for stdio. Configure
the downstream zero-link credential outside prompts through the process environment. Pin a tested host, SDK and protocol
revision when implementing. Defer remote MCP hosting and its authorization design.

**Why use link-api?** [Admin middleware](../services/link-api/internal/middleware/authmiddleware.go) establishes
identity there. The [RPC contract](../services/link-rpc/proto/link/v1/link.proto) accepts a creator ID and currently has
no agent policy. A direct adapter would need to enforce a second policy independently. Keep RPC private. Add a distinct
agent identity at link-api, share validated business operations, and keep policy decisions out of model instructions. No
general public API or new identity microservice is needed.

1. Provision a revocable, expiring credential bound to one administrator, allowed link IDs, scopes and a request budget.
   Start with a local operator-managed allowlist. Retain only a verifier on the server. Deny missing permissions and
   keep administrator tokens out of the adapter.
2. Apply the same resource checks to counts, lists, details and stats. Filter before pagination or aggregation. The
   present list query has no owner filter. Do not fetch all links and rely on the model to discard rows.
3. Define [tool schemas](https://modelcontextprotocol.io/specification/latest/server/tools), bounded outputs,
   cancellation, deadlines and stable error categories. Log principal ID, operation, request ID, decision, latency and
   result. Exclude credentials, raw IPs, full destination URLs and report prompts. Treat titles and descriptions as
   untrusted data.

| Proposed tool             | Scope            | Input and output limits                                                              |
| ------------------------- | ---------------- | ------------------------------------------------------------------------------------ |
| `list_short_links`        | `link:read`      | Up to 20 authorized summaries per page with IDs, codes, status and expiry            |
| `get_short_link`          | `link:read`      | One allowed ID, status and destination host only                                     |
| `get_link_stats`          | `analytics:read` | One allowed ID, explicit UTC window, daily PV/UV, freshness and coverage notes       |
| `compare_link_stats` (M6) | `analytics:read` | Up to ten authorized links, equal windows within 90 days, ranked changes and caveats |

**Exit evidence** — Save a redacted discovery and call transcript from one real host. Test expiry, revocation,
out-of-scope IDs, mixed-access requests, invalid ranges, pagination, rate limits and upstream timeout. A read-only
principal cannot mutate state even through a direct HTTP call. Stop MCP and repeat the redirect smoke test. Roll back by
disabling agent routes and revoking the credential.

## M6 · Evaluate the analysis end to end

Use the external host as the agent runtime. Compute rankings, deltas and date windows deterministically in Go or SQL.
Return the exact evidence used for each claim. Explicitly distinguish missing coverage from zero events. When the prior
period is zero, present the absolute change and leave percentage growth undefined. Never infer per-link losses from a
global drop counter.

**Golden fixture** — Two adjacent complete weeks, equal coverage, distinct channel links.

| Channel    | Prior PV | Current PV | Change | Relative change |
| ---------- | -------: | ---------: | -----: | --------------: |
| Email      |      100 |        140 |    +40 |            +40% |
| Community  |       20 |         40 |    +20 |           +100% |
| Newsletter |        0 |         15 |    +15 |       Undefined |

The correct answer names email for absolute gain and community for percentage growth among nonzero baselines. The data
cannot establish cause. Repeat with a missing day, a partial current day, ambiguous channel names, ties and a title that
tries to instruct the model.

- Build 20 fixed tasks covering 8 normal comparisons, 4 missing or ambiguous inputs, 4 authorization or
  untrusted-content cases and 4 dependency failures. Save reference results and expected tool permissions.
- Compare a deterministic report alone with the agent report on the same fixture. Score task completion, numerical
  accuracy, evidence references, unsupported claims, calls, latency and model usage where available. Limit each demo
  task to six calls and 30 seconds initially.
- Run the suite three times with pinned versions. Require at least 18/20 tasks solved per run, zero unauthorized results
  or writes, and zero fabricated figures. Fail closed on missing authorization. If evidence is incomplete, give a
  qualified answer or ask for clarification. Keep deterministic tool tests separate from live model runs.

**Interview deliverable** — A five-minute demo showing the two-instance failure and fix, the benchmark comparison, a
seven-day report and a denied write. Include the dataset, scoring sheet, a failure example and remaining limitations.

## M7 · Optional controlled creation

Start with one operation, creating a link for an approved destination. Keep target changes, deletion and bulk actions
unavailable. Require an explicit `link:create` grant, an allowed destination policy, quotas and an administrator
approval through a trusted channel independent of the agent.

1. Preview the normalized destination, proposed code, expiry and owner without creating a link. Bind a short-lived
   operation ID to the principal and exact normalized inputs. The approver sees the same values. Any change invalidates
   approval.
2. Recheck permissions, quota and approval at execution. Derive the administrator owner server-side and retain the agent
   identity separately. Keep a durable operation record keyed by principal and operation ID. A replay returns the same
   authorized result. Different inputs conflict.
3. Commit the link, operation result, single-use approval consumption and success audit record together in the RPC-owned
   transaction. Recover a lost response by querying the operation. Log denied and failed attempts separately. Publish
   cache hints only after commit.
4. Verify concurrent duplicate calls, timeout after commit, process restart, changed parameters, expired approval,
   revoked credentials and audit storage failure. One approved operation can create at most one link. Disable writes
   independently while keeping reads and redirects available.

## Implementation discipline and deferred work

Start each implementation milestone only when requested. Keep its tasks on one branch from `main`.
For each task, reproduce the problem, update the relevant English design note, implement the smallest
change and attach local test evidence. Review migrations, backfills and rollback procedures separately
before schema work. Review the full milestone before opening its [single PR](17-git-workflow.md#milestone-pull-requests).
Follow [repository rules](../AGENTS.md) for generation and commit approval.

Defer AIOps until traces can explain the M4 fault cases. Revisit a separate analytics store only if profiling shows
sustained database contention. Leave multi-tenancy, remote MCP, autonomous remediation, vector search and a dedicated
chat UI outside these releases.

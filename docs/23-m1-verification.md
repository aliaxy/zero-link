# M1 admin session verification

## Scope and revision

The [M1 plan](22-m1-admin-sessions.md#task-tracker) maps each implementation
task to its tested revision. The release comparison starts at `adddd72`
(`main`). The clean M1-07 revision is `9d8e228`. The source changes
in `b722af8` match the review candidate. The patch below has SHA-256 `7eb5e130e7130eeb00b4eedc96166e5ec29ff66a308e4ada7a66d12b8436bd57`.

```bash
git diff --binary 9d8e228 b722af8 -- Makefile services web ':!*.md' | shasum -a 256
```

## Clean revision

**M1-08 passed local acceptance at `b722af8b0fcfbcef665da46c94246b12325e9542`.**
The checkout stayed clean through all seven jobs, full integration, the
browser pass and the release rehearsal. Both Go binaries reported this
revision and `vcs.modified=false`. The unit and integration reports recorded
`revision=b722af8`. All seven job summaries ended with `cleanup_exit=0` and
`phase=complete exit=0`. Docker container and volume inventories matched
before and after the run. The browser pass removed two stores and the
release exercise removed five. Both removed their temporary directories,
including TLS material and any browser profiles.

The [automated results](#automated-results) include the clean rerun alongside
earlier measurements. The [browser pass](#browser-observations) and
[release rehearsal](#release-rehearsal) used newly built artifacts.
No release was deployed. The maintainer owns
the remaining [PR and main verification](22-m1-admin-sessions.md#milestone-pr).
Record both run links and SHAs after an authorized merge.

## Environment and reproduction

On macOS arm64, use the project shell with Go 1.27.5, Node 22.24.0,
pnpm 12.9.0, Docker 29.10.2 and migrate 4.20.1. Use disposable MySQL
8.4.13 and Redis 7.4.12 on random loopback ports. Do not load local YAML,
a development environment file or a persistent Compose project.

```bash
devenv shell
export CI=true ZERO_LINK_TEST_DEBUG_HOLD=0s
unset ZERO_LINK_TEST_RESULTS
mkdir -p .cache
results=$(mktemp -d .cache/m1-checks.XXXXXXXX)
for job in quality race services spa session compose e2e
do
  bash tests/ci/run.sh "$job" "$results/$job" || break
done
make test-integration
```

Inspect all seven `summary.txt` files for successful execution, verification
where applicable, `cleanup_exit=0` and `phase=complete exit=0`. Check the
named unit and integration results under `.cache/test-results/`. Record the
Docker container and volume inventories before and after. Keep raw files
private. Only the counts and observations below belong in the release record.

For the two-version rehearsal, extract `git archive adddd72` into a temporary
directory. Build the fallback there and the candidate at its source root.
Run these commands separately for each version with a private output directory.

```bash
build=$(mktemp -d)
go build -o "$build/link-rpc" ./services/link-rpc
go build -o "$build/link-api" ./services/link-api
make web-install-frozen
make web-build
cp -R web/admin/dist "$build/dist"
```

Follow the [operator sequence](11-deployment-design.md#session-cutover)
and [browser steps](22-m1-admin-sessions.md#local-browser-acceptance) below.
The local driver was disposable. The commands build both versions and run
the automated checks. A separate operator-controlled pass exercises the
proxy, browser and version changes.

## Automated results

Elapsed seconds include setup and cleanup. Several jobs overlapped.
The review candidate column combines checks on backend patch
`7064e5c3cbf0429ad263e2ddf7bddf4ad85ea2df5fc5cb7e9acb237786ec29b4`
with the frontend rerun after the last SPA fix. The clean `b722af8` column
uses one revision throughout. These local runs used warm caches, so their
times should not set CI budgets.

| Check                  | Clean `9d8e228` | Review candidate | Clean `b722af8` | Evidence                                             |
| ---------------------- | --------------- | ---------------- | --------------- | ---------------------------------------------------- |
| Quality                | 29 s            | 33 s             | 33 s            | 148 tests, 137 subtests, strict vulnerability checks |
| Race and coverage      | 26 s            | 20 s             | 33 s            | Same test counts, 27.4% statement coverage           |
| Service build          | 21 s            | 10 s             | 18 s            | API and RPC                                          |
| SPA build              | 8 s             | 7 s              | 5 s             | Frozen installation and production bundle            |
| Frontend Session Tests | 3 s             | 3 s              | 4 s             | 113 then 120 tests in eight files, zero skips        |
| Compose                | 22 s            | 86 s             | 16 s            | Configuration and shipped binary checks              |
| Isolated E2E           | 55 s            | 41 s             | 40 s            | 20 tests and 12 subtests                             |
| Full integration       | 152 s           | 165 s            | 147 s           | Three packages, 42 tests, 65 then 66 subtests        |

All seven jobs passed on the first attempt at `b722af8`, including E2E.
The earlier [failure and retests](#review-and-retests) remain recorded.

The Node suite simulated ten expired responses, one refresh, eight query
replays and no write replays. The [report validator](../tests/ci/session-report.mjs)
verified those counts. See [M1-07](22-m1-admin-sessions.md#m1-07-local-results)
for negative controls. The browser pass uses a different workload.

## Failure handling

- [Dependency tests](../tests/internal/testenv/session_http_test.go) made the
  session table unavailable. Profile, login, rotation and logout failed with
  503. The existing cookie could rotate after recovery. Stopping Redis
  returned 503 on login and rotation. MySQL logout and password revocation
  still took effect. Exhausting an actual quota is a separate 429 case.
- In the release exercise, stopping RPC caused a protected profile request
  to return 503. After a same-key restart the live pair still worked.
- [Simulated network errors](../web/admin/tests/session/recovery.test.js)
  distinguished a known pre-consumption failure from a lost reply. Unknown
  rotation outcomes block recovery. Link writes with ambiguous 503 responses
  require a state check. No mutation was automatically replayed.
- [Session transactions](../services/link-rpc/internal/server/adminservice/sessions_integration_test.go)
  exercise competing refreshes, password and logout races, expiry boundaries
  and rollback. See the [original evidence](22-m1-admin-sessions.md#m1-03-local-results).

## Browser observations

Use the production bundle and both real services with a private
HTTPS origin on `127.0.0.1`. Serve SPA routes from the bundle, strip `/api`
when forwarding requests and preserve Origin, Date, credential and activity
headers. Pin the temporary certificate for this process only. Launch local
headless Chrome 159.0.8154.113 with an empty data directory. Use two isolated
browser contexts and native Web Locks, BroadcastChannel and cookie storage.
The local driver operated the UI through Chrome's debugging pipe. No browser
dependency or browser job was added to CI.

With access, idle and absolute settings of 4, 30 and 65 seconds respectively,
check the following on a synthetic owner and an existing short link.

1. Login displayed the expected owner and link. Reload rotated the cookie
   and restored the list. The host-only refresh cookie was Secure, HttpOnly,
   SameSite Strict and scoped to `/api/admin`. Session storage was empty.
   Local storage held only marker IDs, state and two non-secret flags.
2. Two tabs shared one session. A second context obtained a different cookie.
   Hold both expired GET responses at the proxy using distinct search terms.
   Release them together. Two 401s produced one rotation and two successful
   reads. The session remained usable.
3. A single expired create returned 401. The page renewed and prompted for
   manual resubmission. A wrong current password returned 403 with an inline
   explanation and zero refreshes.
4. Disconnect both tabs and sign out. Both hid the list. Reload the shell
   while the API remains unreachable. The pending state survived. Reconnection
   completed logout before any refresh. The independent context still read
   the list.
5. Log in again and change the password. Both tabs returned to login. The
   independent context received 401 on its next read. The old password
   failed and the replacement succeeded.
6. Repeat with access, idle and absolute settings of 3, 8 and 16 seconds.
   A background reload and rotation did not extend idle. A new login
   survived beyond eight seconds with five successful foreground reads and
   two rotations. The page locked 15.62 seconds after the list appeared
   on `b722af8`, compared with 15.56 seconds on the review candidate.
   The SPA budgets for transit time and HTTP Date precision. Each complete
   browser pass took 54 seconds including setup and cleanup.

## Release rehearsal

Use new secrets on every version change. Retain the current key only for
a same-version restart. Keep proxy and service logs free of credentials.
Run the following with a 120-second access TTL and candidate idle and
absolute limits of 300 and 900 seconds.

1. Start the fallback at migration 3. Replace the seeded password, verify
   login and create a redirect. Check an in-memory database backup. Apply
   migration 4. The old profile still worked and the owner hash was unchanged.
2. Stop the fallback. Inspect the complete legacy refresh namespace and
   quarantine its Redis instance. Start the candidate with an empty store.
   Both old credentials failed with 401. The obsolete JSON refresh body
   returned 400 and a foreign Origin returned 403. Fresh login succeeded.
3. Stop RPC, check failure, restart the pair and rotate the live cookie.
   Stop writers, revoke all MySQL sessions and verify zero open rows.
   A separate offline restoration of the pre-revocation dump still had
   live sessions. Revoking those rows left zero unrevoked rows on the
   restored copy. It never served traffic or replaced the current owner.
   Restart the old Redis instance in isolation and confirm legacy keys
   survived persistence. Keep that store disconnected from the fallback.
4. Restore the fallback HTTP contract with another clean Redis instance.
   The original pair and both candidate generations failed on rollback
   and restart. A fresh fallback login worked. The owner hash was unchanged.
5. Upgrade again with another isolated store. All four prior pairs failed
   before and after restart. The new login and refresh worked, migration 4
   stayed clean and the public link still returned 302 to its original
   destination. No request followed the redirect.

The clean `b722af8` rehearsal against `adddd72` repeated all five steps
in 27 seconds including setup and cleanup. The earlier candidate took 25 seconds.
The rollback target retains its known SPA login defect. Only its HTTP
capability was used. Never reopen management on an unverified restore.

## Authorization cost

Each protected request now validates the session through RPC against the
MySQL primary. A foreground request can also update the idle deadline.
The profile endpoint already used RPC. Compare the complete request path
with five warm-ups and 50 serial HTTPS GETs per version, sorting durations
and taking observations 25 and 48 for p50 and p95.

| Profile request   | p50     | p95     |
| ----------------- | ------- | ------- |
| `adddd72`         | 0.57 ms | 0.75 ms |
| Review candidate  | 1.05 ms | 1.91 ms |
| Observed increase | 0.48 ms | 1.16 ms |

The clean rehearsal repeated the sample with both versions rebuilt.

| Profile request   | p50     | p95     |
| ----------------- | ------- | ------- |
| `adddd72`         | 0.59 ms | 0.69 ms |
| `b722af8`         | 1.69 ms | 2.38 ms |
| Observed increase | 1.10 ms | 1.69 ms |

These requests omitted the foreground header. The sample includes the
proxy and the existing profile lookup. It cannot isolate transaction cost,
measure foreground writes or predict performance under concurrency.

Keep [Baseline A](benchmarks/baseline-a.md) at its original revision.
These management requests provide no new public redirect baseline.
Baseline B remains scheduled after M3.

## Review and retests

The review covered `main` through `9d8e228` and the subsequent candidate.
It identified a quota failure during logout, an ambiguous link-write
response, delayed deadline handling and a legacy owner timestamp interpreted
as UTC. The candidate includes regressions for those cases, a fixed-category
structured limiter error log and corrected API and fixture documentation.
A second review extended the storage tests to 503, uncertain writes,
successful password changes and uncertain password outcomes. The client
reserves marker space at sign-in and hides protected data before persisting
those changes.

At `7064e5c3` (patch prefix), a pending logout could still be overwritten
by an uncertain password outcome when storage was full. A new storage
probe could also block recovery after reload. The final SPA reserves two
independent flag slots up front. The [quota tests](../web/admin/tests/session/routing.test.js)
reject new keys and all growth after login. A lost password reply still
led to one logout request and preserved the warning. Running the updated
storage assertion against the earlier bundle failed at login because
that build lacked the reserved flags. The rebuilt bundle passed.

An intermediate candidate missed a cleanup caller after the owner-lock
refactor. Compilation failed. After correcting the call, lint rejected long
lines. Reformatting restored the build and Quality checks.

The first review patch on `9d8e228` had SHA-256
`b293c8d37306b0611e86a5a177ad624a24577f95a4cf2d7f4f24b75a37069291`.
Its concurrent E2E run reported 31 passes and one failure in 124 seconds.
The sanitized summary withheld the individual case. The cause is unconfirmed.
A separate repeat of the identical patch passed all 32 cases in 38 seconds.
Full integration also passed with 42 tests and 66 subtests in 164 seconds.
The maintainer owns investigation if this recurs. The clean `b722af8`
run passed all 32 cases in 40 seconds.

Early local driver attempts stalled with identical concurrent URLs and a
selector matching two dialogs. Distinct queries and a scoped selector fixed
the harness. Under load, a sixth search also missed the shortened deadline.
Use five foreground reads and verify that the page remains open beyond idle
before observing expiry.

# ADR 0006 · Keep admin sessions and refresh history on the MySQL primary

## Decision and scope

The [M1 contract](../22-m1-admin-sessions.md#ordering-and-failure-cases) requires
the next authorization after logout or a password change to observe revocation.
A signed JWT can outlive logout. Updating Redis after a MySQL password commit
leaves a failure window. The primary can lock the owner, change the password
and revoke all that owner's sessions in one transaction. Each protected request
will pay for an RPC and a primary read. Never authorize from a replica or a positive
cache hit. Public redirects need no session lookup.

M1-02 adds only [storage](../04-storage-design.md#m1-session-storage). M1-03 owns
the transactions and cleanup worker. The running services keep their old protocol
until the coordinated switch. Redis retains quotas and caches afterwards.

## Identity and lifetime

- Use a fresh random 16-byte session ID per login. Bind it to one existing owner.
  Give the API only the raw refresh credential and pass its 32-byte SHA-256 digest
  to the RPC service. Never write raw credentials to MySQL, logs or reports.
  Exact byte lengths and binary comparisons avoid text collation and padding.
- Store UTC instants to microseconds. Sample time after acquiring the locks.
  Start with 30 minutes idle and eight hours absolute by default. Freeze the
  absolute deadline. Only an authenticated foreground action advances activity
  and its idle deadline. Check expiry before extending either activity field.
  The earlier deadline wins even if the idle deadline crosses the absolute one.
- Require an active owner, matching session, no revocation, time strictly before
  both deadlines and a current credential. Reject a missing current row. Foreign
  keys restrict parent deletion. The digest primary key covers current and spent
  credentials across owners. A unique session slot allows one unconsumed row
  and any number of consumed rows with a NULL slot.

## Transaction review for M1-03

1. Find a candidate owner and session by ID or digest. This preliminary lookup
   grants no access. On the primary, lock the owner first, then the session,
   then its credential. Recheck membership, status and times using locking
   reads. The exclusive owner lock serializes writers for that account. Password
   changes recheck the initiating session and its credential first, then issue
   the owner-wide update in session ID order. Compute password hashes outside
   the lock and recheck the stored hash inside.
2. Insert a session and its first digest together. For rotation, mark exactly
   one current digest consumed, then insert its replacement. Roll back both
   on failure. The database enforces at most one current digest. The transaction
   must supply the one required at commit. Release credentials only after commit.
3. Keep all spent digests while the session can authorize. Confirmed replay
   commits revocation of that session before returning a denial. Unknown digests
   cannot revoke anything. Logout stamps the session. Password change stamps
   all unrevoked sessions for that owner in the password transaction.

### M1-03 implementation

The [session store](../../services/link-rpc/internal/model/sessions.go) owns the
transaction like the existing link archiver. It uses a dedicated UTC `database/sql`
pool against the configured primary, capped at 16 open connections. This keeps bound
hashes and digests out of statement logging and makes the commit result explicit.
Both legacy and session-aware admin reads bypass the generated admin cache.
Both password RPCs revoke all MySQL sessions. The legacy HTTP path still owns
Redis token revocation until M1-04.

The API generates a fresh 32-byte random credential per login or rotation and
sends only the SHA-256 digest of its URL-safe encoding. The server returns the
owner profile, session ID and both UTC deadlines in Unix microseconds. Logout
accepts a digest from the same session even after a racing rotation. Deleting a
cookie and the HTTP error contract belong to M1-04.

Map an invalid session or login to `Unauthenticated`, an incorrect current password
on the session-aware RPC to `PermissionDenied` and a failed commit to `Unknown`.
The legacy password RPC preserves `Unauthenticated` for an incorrect password.
Reserve `Aborted` for confirmed pre-commit store failures. A transport error such
as `Unavailable` or a lost response leaves the outcome uncertain. Do not repeat
a mutation automatically. Only a confirmed abort permits a later manual retry.
Disable request content logging for AdminService on both sides.

## Retention and capacity

One login with N rotations uses one session and N + 1 credential rows. The
digests alone occupy 32 × (N + 1) bytes before IDs, timestamps, indexes and
InnoDB overhead. Reloads can rotate more often than JWT expiry. Monitor row
counts and oldest due time. Never trim live history to meet a storage target.

Scan up to 100 due sessions in `(cleanup_at, session_id)` order without locks.
For each, lock the owner and session in the order above and recheck eligibility.
Delete at most 500 child rows per transaction using the session index, then
delete the parent only when no children remain. Commit and yield between
batches. Revisit unfinished parents on the next pass. A stalled worker cannot
prolong validity. Restrictive foreign keys prevent an unbounded cascade.
The [worker](../../services/link-rpc/internal/cleanup/sessions.go) runs at startup
and once a minute. Shutdown cancels the pass and waits before closing the pool.

## When to reconsider

Revisit owner locking if concurrent devices regularly block one another or
primary reads push protected requests beyond their agreed latency budget.
Revisit cleanup throughput if the oldest due row keeps aging across successful
passes under steady traffic. Measure lock waits, request latency and backlog
together before changing the locking protocol or batch sizes. Preserve immediate
revocation and replay detection when evaluating alternatives.

## Migration and recovery review

- **Upgrade** — Start at clean version 3 with a verified backup. Create the
  session table before its child. Neither table needs a backfill. Never
  import Redis keys, old JWTs or password hashes. Verify clean version 4,
  empty new tables and unchanged owners, links and counters before cutover.
- **Locks** — Adding a foreign key can wait on metadata locks on `admin_user`.
  Drain long transactions and use a bounded metadata lock wait on the migration
  connection. MySQL DDL commits per statement. On a dirty version or partial
  change, stop deployment, inspect both definitions and migration state, and
  reconcile them against the backup before retrying. Never blindly force a version.
- **Application rollback** — Keep both tables. Follow the
  [cutover procedure](../22-m1-admin-sessions.md#cutover-and-rollback) to invalidate
  credentials and rotate keys. Reverting the application alone cannot restore trust.
- **Schema reversal** — Dropping the child and then its parent permanently
  discards current credentials, replay evidence and revocations. Outside disposable
  tests, require separate human review of the backup, stopped consumers and
  accepted session loss. Recover business data from a verified backup if necessary.
  Invalidate all restored sessions before reopening access. Reapplying version 4
  creates empty tables and requires fresh logins.

## Verification

Run `make test-integration` with local Docker. The
[fresh store test](../../tests/internal/testenv/stores_test.go) applies all
repository migrations and checks both empty tables. The separate
[migration test](../../tests/internal/testenv/session_migration_test.go) starts
with only versions 1–3, seeds an owner, link and daily counters, and checks
clean versions 3 → 4 → 3 → 4. Each upgrade must start empty. Reversal must
remove both populated tables and preserve the business fixture.

On the M1-02 working tree, the first upgrade failed at version 3 before the SQL
was added. After adding the pair, both upgrades rejected duplicate IDs, duplicate
digests across sessions, a second current slot, missing parents, malformed lengths
and invalid times. Two spent credentials coexisted with one current credential.
The checks exercised idle, absolute and revoked cleanup times to microsecond
precision. On both upgrades, MySQL selected the primary keys for session and
digest lookup, `uk_refresh_current` for the current slot, `idx_session_owner`
for owner lookup and `idx_session_cleanup` for the due scan. These are fixture
plans. Measure contention and production cardinalities separately.

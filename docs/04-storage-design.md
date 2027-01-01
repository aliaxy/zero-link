# Storage Design

## Principles

- MySQL is the source of truth.
- Redis currently holds caches, rate limits and refresh sessions. M1-02 adds the tables
  for the [session cutover](#m1-session-storage). Redis remains in use until the switch.
- Use explicit SQL or go-zero generated models; do not introduce an ORM.
- Pass `context.Context` through all database operations.
- Use parameterized queries for all user-controlled values.
- Convert `sql.ErrNoRows` into domain-level not-found errors.
- Use `golang-migrate` with reviewed versioned SQL for schema changes.

## Stage 3 Tables

Stage 3 introduces the first business schema for administrator authentication and short-link management only.

### admin_user

Purpose: store administrator accounts.

Columns:

- `id BIGINT PRIMARY KEY AUTO_INCREMENT`
- `username VARCHAR(64) NOT NULL`
- `password_hash VARCHAR(255) NOT NULL`
- `status TINYINT NOT NULL`
- `created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP`
- `updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP`

Indexes:

- Unique index on `username`.
- Index on `status`.

### short_link

Purpose: store short-code mappings.

Columns:

- `id BIGINT PRIMARY KEY AUTO_INCREMENT`
- `code VARCHAR(32) NOT NULL`
- `origin_url TEXT NOT NULL`
- `title VARCHAR(255) NOT NULL DEFAULT ''`
- `description VARCHAR(1024) NOT NULL DEFAULT ''`
- `status TINYINT NOT NULL`
- `expire_at DATETIME NULL`
- `created_by BIGINT NOT NULL`
- `created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP`
- `updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP`
- `deleted_at DATETIME NULL`

Indexes:

- Unique index on `code`.
- Index on `status`.
- Index on `created_at`.
- Index on `created_by`.
- Index on `expire_at`.

Constraints:

- Foreign key from `short_link.created_by` to `admin_user.id`.

## Stage 5 Analytics Tables

Stage 5 adds visit event and daily stat tables under `migrations/000002_stage5_analytics`.

### visit_event

Purpose: store visit-level analytics events.

Columns:

- `id BIGINT PRIMARY KEY AUTO_INCREMENT`
- `link_id BIGINT NOT NULL`
- `code VARCHAR(32) NOT NULL`
- `visited_at DATETIME(6) NOT NULL`
- `ip_hash VARCHAR(64) NOT NULL DEFAULT ''`
- `user_agent VARCHAR(512) NOT NULL DEFAULT ''`
- `referer VARCHAR(1024) NOT NULL DEFAULT ''`
- `device VARCHAR(16) NOT NULL DEFAULT 'unknown'`

Indexes:

- Index on `link_id, visited_at`.

Notes:

- No foreign key from `link_id` to `short_link.id`; analytics writes are fire-and-forget and must not fail if a link is
  deleted.
- `ip_hash` is HMAC-SHA256 of the raw IP with a server-side salt stored only in `link-rpc` config.
- `device` is one of `bot`, `mobile`, `desktop`, `unknown` (detected from User-Agent).
- `browser`, `os`, `country`, `province`, and `city` are deferred to a later stage.

### link_daily_stat

Purpose: store daily aggregate analytics.

Columns:

- `id BIGINT PRIMARY KEY AUTO_INCREMENT`
- `link_id BIGINT NOT NULL`
- `stat_date DATE NOT NULL`
- `pv BIGINT NOT NULL DEFAULT 0`
- `uv BIGINT NOT NULL DEFAULT 0`

Indexes:

- Unique index on `link_id, stat_date` (`uk_link_daily_stat`).

Notes:

- `UpsertStats` increments PV and conditionally increments UV based on a separate prior-visit lookup.
  See [accounting limitations](07-analytics-design.md).
- No foreign key from `link_id`; same reason as `visit_event`.

## Stage 8 Data Lifecycle Tables

Stage 8 adds two tables under `migrations/000003_data_retention` to support data retention and code reuse prevention.

### short_link_archive

Purpose: permanent archive of soft-deleted short-link rows after they exceed the retention window (default 365 days).

Columns:

- `id BIGINT NOT NULL` — preserves the original `short_link.id`; not auto-increment.
- `code VARCHAR(32) NOT NULL`
- `origin_url TEXT NOT NULL`
- `title VARCHAR(255) NOT NULL DEFAULT ''`
- `description VARCHAR(1024) NOT NULL DEFAULT ''`
- `status TINYINT NOT NULL`
- `expire_at DATETIME NULL`
- `created_by BIGINT NOT NULL`
- `created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP`
- `updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP`
- `deleted_at DATETIME NULL`

Indexes:

- `KEY idx_sla_code (code)`.
- `KEY idx_sla_deleted_at (deleted_at)`.

Notes:

- No `UNIQUE KEY` on `code` and no foreign keys. `INSERT IGNORE` ensures idempotency on crash-restart.
- Preserves original identity: `id` equals the original `short_link.id`.

### reserved_code

Purpose: retain a permanent record of archived codes. Custom creation checks this record.

Columns:

- `code VARCHAR(32) NOT NULL` — primary key.
- `reserved_at DATETIME NOT NULL`.

Notes:

- The primary key indexes `code`.
- Written during the archival step: after a row is moved from `short_link` to `short_link_archive`, its code is inserted
  here with `INSERT IGNORE`.
- `CreateShortLink` checks this table for custom codes before allowing creation.

## M1 session storage

Migration `000004` adds empty InnoDB tables. [ADR 0006](adr/0006-admin-session-storage.md)
defines the transaction boundaries, retention cost and recovery procedure. The schema
alone changes no authentication behavior.

| Table                 | Key and relationship                                                                     | Access paths                                                                                         |
| --------------------- | ---------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| `admin_session`       | Random 16-byte `session_id` primary key, `owner_id` references `admin_user.id`           | Primary lookup, `(owner_id, revoked_at)` for revocation, `(cleanup_at, session_id)` for expiry       |
| `admin_refresh_token` | 32-byte SHA-256 `digest` primary key, `session_id` references `admin_session.session_id` | Digest lookup and unique `(session_id, current_slot)` for the current credential and session history |

Use UTC `DATETIME(6)` for all instants. Login sets `created_at`, `last_activity_at`,
`idle_expires_at` and an immutable `absolute_expires_at`. The generated `cleanup_at`
is the earliest of the two deadlines and any `revoked_at`. Reject at equality.
Each credential records `issued_at` and a nullable `consumed_at`. The generated
`current_slot` is 1 until consumption and NULL afterwards. A live session must have
one current credential. The unique index prevents a second one and the writer
must commit creation or rotation with the replacement present.

## Data Retention Policy

The cleanup runner in `services/link-rpc/internal/cleanup/` executes once on startup and then every 24 hours. Retention
windows and batch sizes are controlled by `Retention.*` config fields (with zero-value defaults applied in
`NewServiceContext`):

| Data                        | Default retention | Cleanup action                                                     |
| --------------------------- | ----------------- | ------------------------------------------------------------------ |
| `visit_event`               | 90 days           | Batch DELETE by `visited_at`                                       |
| `short_link` (soft-deleted) | 365 days          | INSERT IGNORE to archive → INSERT IGNORE to reserved_code → DELETE |
| `link_daily_stat`           | 730 days          | Batch DELETE by `stat_date`                                        |

The [runner](../services/link-rpc/internal/cleanup/shortlinks.go) processes batches
(default 1,000). A soft delete sets `deleted_at`. The row continues to occupy
its unique code until the retention cutoff. Cleanup then proceeds in two steps.

1. [LinkArchiver](../services/link-rpc/internal/model/linkarchiver.go) inserts the
   archive copy and code reservation in one MySQL transaction using `INSERT IGNORE`.
2. After commit, the [model](../services/link-rpc/internal/model/shortlinkmodel.go)
   runs `HardDelete` separately, passing both ID and code keys for cache invalidation.
   If interrupted between phases, the soft-deleted row remains eligible for retry.

## Consistency Strategy

- Custom creation checks `reserved_code`. The generated-code path skips that check.
  M2 covers this gap, case handling and concurrent claims.
- A local filter miss can stop resolution before the Redis-backed model reads
  MySQL. See [cache behavior](05-cache-and-redirect-design.md).
- A 302 queues best-effort analytics. Event insertion and daily aggregation are
  separate writes. The [analytics design](07-analytics-design.md) describes their failure modes.

## Migration Workflow

Run `make migrate-up` only against the intended persistent development database.
[Full Compose](11-deployment-design.md) uses a migration container. The isolated
runners apply repository migrations to fresh stores.

Follow the [migration policy](../migrations/README.md#policy). Each version needs
a paired `.up.sql` and `.down.sql`. Require human review of schema changes,
backfills and explicit rollback scripts before applying destructive migrations.
Document how to restore lost data when reversing the schema alone is insufficient.

# Migrations

Versioned SQL migrations managed by `golang-migrate`.

## Local Usage

Create local environment values first:

```bash
cp .env.example .env.local
```

Ensure `.env.local` contains `ZERO_LINK_MIGRATE_DSN`, then run:

```bash
make infra-up
make migrate-up
```

`make migrate-down` reverses the latest local schema step. At version 4 this destroys
all admin sessions and refresh history. Leave the tables in place on application rollback.

## Versions

### 000001 — Stage 3 Initial Schema

Creates `admin_user` and `short_link`.

Seeds a local/dev administrator:

- Username: `admin`
- Password: `zerolink`

The migration stores only the bcrypt password hash. The plaintext password is documented here for local development only.

### 000002 — Stage 5 Analytics

Creates `visit_event` and `link_daily_stat`.

### 000003 — Data retention

Creates `short_link_archive` and `reserved_code`.

### 000004 — Admin sessions

The [upgrade](000004_admin_sessions.up.sql) creates empty session and refresh
digest tables without a backfill. The [reversal](000004_admin_sessions.down.sql)
permanently drops both. Reapplying creates no sessions. Review
[ADR 0006](../docs/adr/0006-admin-session-storage.md#migration-and-recovery-review)
for lock risks, backup requirements and credential invalidation.

## Policy

- Add one `.up.sql` and one `.down.sql` file for every migration version.
- Review SQL before applying it to shared environments.
- Keep business schema migrations separate from generated go-zero code changes.

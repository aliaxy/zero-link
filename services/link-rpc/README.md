# link-rpc

go-zero gRPC service for zero-link. Owns credential verification, business validation, and all MySQL/Redis access.

## RPC Methods

| Method                  | Description                                                       |
| ----------------------- | ----------------------------------------------------------------- |
| `Check`                 | Readiness check (MySQL + Redis connectivity)                      |
| `AuthenticateAdmin`     | Verify credentials, return admin profile                          |
| `GetAdminProfile`       | Fetch admin by ID                                                 |
| `ChangePassword`        | Internal password change and revocation of all owner sessions     |
| `CreateAdminSession`    | Verify credentials and start a session                            |
| `ValidateAdminSession`  | Check the primary and record foreground activity                  |
| `RotateAdminSession`    | Consume a digest and detect replay                                |
| `RevokeAdminSession`    | End a single session                                              |
| `ChangeSessionPassword` | Check a live session, update the password and revoke all sessions |
| `CreateShortLink`       | Create and persist a short link                                   |
| `ListShortLinks`        | Paginated list with optional keyword/status filter                |
| `GetShortLink`          | Fetch single short link by ID                                     |
| `UpdateShortLink`       | Update mutable fields, invalidate Redis cache                     |
| `DeleteShortLink`       | Soft-delete, invalidate Redis cache                               |
| `ResolveShortLink`      | Redis-cached code lookup for redirect                             |
| `RecordVisit`           | Insert visit event, upsert daily PV stat                          |
| `GetLinkStats`          | Query daily PV/UV for a date range (max 90 days)                  |

## Configuration

Copy the example config and edit for local values:

```bash
cp etc/link-rpc.example.yaml etc/link-rpc.local.yaml
```

Set `Dependencies.MySQL.DataSource`, `CacheRedis`, `Analytics.IPSalt`,
`Session.IdleSeconds` and `Session.AbsoluteSeconds`. Apply migration `000004`
before serving [management requests](../../docs/06-api-design.md#session-operations).

## Run

```bash
make run-rpc
```

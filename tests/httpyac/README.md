# Manual HTTP smoke checks

Use a disposable development instance with [host services](../../docs/10-local-development.md)
or [Compose](../../docs/11-deployment-design.md). These requests change real state.
For an automatic run with private stores, use `make test-e2e` instead.

From the repository root in `devenv shell`, create the ignored private file once.
Keep passwords, response bodies and tokens private. The example credentials are
for the development seed only. Choose a matching profile.

| Profile                | `origin`                | `baseUrl`                   | API cookie path |
| ---------------------- | ----------------------- | --------------------------- | --------------- |
| Host YAML and Vite     | `http://localhost:5173` | `http://localhost:5173/api` | `/api/admin`    |
| Direct host override   | `http://127.0.0.1:8080` | `http://127.0.0.1:8080`     | `/admin`        |
| Direct Compose example | `http://localhost:8080` | `http://localhost:8080`     | `/admin`        |

Set `redirectBaseUrl` to the direct API root for short codes. The session requests
include `Origin` and `X-Zero-Link-CSRF: 1`. Keep cookies in the client's jar.

```bash
cp tests/httpyac/http-client.example.env.json tests/httpyac/http-client.private.env.json
httpyac send tests/httpyac/health.http -e local --all
httpyac send tests/httpyac/admin.http -e local -n logout --output short --output-failed none
```

The `logout` request references `refresh`, which references `login`. A fresh CLI
invocation runs all three with one cookie jar. Expect three 200 responses.
Run named requests only. Sending all of `admin.http` can change the password
and delete a link.

For management checks run `httpyac send tests/httpyac/admin.http -e local -n login --output body`
in a private terminal and copy only `data.access_token` into `accessToken` in the
ignored file. Clear it when done. The refresh secret never appears in JSON.

```bash
httpyac send tests/httpyac/admin.http -e local -n profile
httpyac send tests/httpyac/admin.http -e local -n createLink
```

Copy the new link's `data.id` into `linkId` and `data.code` into `linkCode`.
Set `fromDate` and `toDate` to today's UTC date in `YYYY-MM-DD` format for the
range query. Use dates covering the visit if the UTC day changes.

```bash
httpyac send tests/httpyac/admin.http -e local -n getLink
httpyac send tests/httpyac/analytics.http -e local -n redirect
httpyac send tests/httpyac/analytics.http -e local -n linkStats
httpyac send tests/httpyac/analytics.http -e local -n linkStatsRange
```

Compare the 302 `Location` with the link destination. Redirect following is disabled.
Poll stats for the daily row in `data.items` because recording is asynchronous.
The first visit on a fresh link should eventually produce one PV. Repeating the
redirect adds visits. Querying stats alone does not.

## Optional requests

- Run `httpyac send tests/httpyac/admin.http -e local -n refresh --output short`
  to check login and rotation together. Separate CLI invocations start fresh jars.
- Use `listLinks` and `updateLink` to inspect and edit your test link. Run `deleteLink`
  only for that link after checking stats. The soft-deleted code should return 404.
- Use `changePassword` only on a disposable account after setting `newAdminPassword`.
  Update `adminPassword` after success, clear the replacement value and log in again.
  See [session security](../../docs/08-security-design.md).

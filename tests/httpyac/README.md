# Manual HTTP smoke checks

Use a disposable development instance with [host services](../../docs/10-local-development.md)
or [Compose](../../docs/11-deployment-design.md). These requests change real state.
For an automatic run with private stores, use `make test-e2e` instead.

From the repository root in `devenv shell`, create the ignored private file once.
Keep passwords, response bodies and tokens private. The example credentials are
for the development seed only. Set `baseUrl` to the API root without the Vite prefix.

```bash
cp tests/httpyac/http-client.example.env.json tests/httpyac/http-client.private.env.json
httpyac send tests/httpyac/health.http -e local --all
httpyac send tests/httpyac/admin.http -e local -n login
```

Expect HTTP 200 for both probes and login. Copy `data.access_token` into `accessToken`
and `data.refresh_token` into `refreshToken`. Only the access JWT goes in the bearer
header. Select requests by name. Running all of `admin.http` also attempts a password
change and deletion.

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

- Run `httpyac send tests/httpyac/admin.http -e local -n refresh` to rotate the
  refresh token. Replace **both** private values from the response before continuing.
- Use `listLinks` and `updateLink` to inspect and edit your test link. Run `deleteLink`
  only for that link after checking stats. The soft-deleted code should return 404.
- Use `changePassword` only on a disposable account after setting `newAdminPassword`.
  Update `adminPassword` after success, clear the replacement value and log in again.
  See [session limitations](../../docs/08-security-design.md).

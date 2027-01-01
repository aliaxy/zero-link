# web/admin

Vue 3 + Vite + Element Plus admin SPA for zero-link.

## Stack

- **Vue 3** — Composition API
- **Vite 6** — dev server and build
- **Element Plus** — UI component library
- **Pinia** — state management (auth store)
- **Vue Router 4** — client-side routing
- **ECharts + vue-echarts** — PV/UV analytics chart
- **axios** — HTTP client with auth interceptor
- **dayjs** — date formatting
- **Geist Variable** — typography

## Pages

| Route              | Description                                         |
| ------------------ | --------------------------------------------------- |
| `/login`           | Administrator sign in                               |
| `/links`           | Link list with search, filter, create, edit, delete |
| `/links/:id`       | Link detail with edit form and short URL preview    |
| `/links/:id/stats` | Daily PV/UV chart and data table                    |

## Local Development

From the repository root, run `devenv shell` for Node.js 22 and pnpm, then install dependencies:

```bash
make web-install
```

Create a local environment file:

```bash
cp web/admin/.env.example web/admin/.env.local
```

Start the dev server (proxies `/api/*` and `/:code` to link-api):

```bash
make web-dev
```

Open `http://localhost:5173`. The dev server requires this port to match the
[API origin and cookie path](../../docs/10-local-development.md#session-settings).

## Sessions

Use a modern browser with site storage, Web Locks and BroadcastChannel.
The application calls `/api/admin` on the same origin. The API sets an
HttpOnly cookie and returns an access token that stays in memory. Login,
recovery, logout and password changes use a separate client. Only the
password change sends a Bearer token on that client.

One tab rotates at a time. Tabs share the new access token through
BroadcastChannel. Local storage holds only non-secret coordination IDs,
a phase, an optional public status code and pending flags for logout and
password changes. The
client uses the HTTP `Date` header when present to account for device clock
skew. The server enforces all deadlines. Losing a rotation response
requires a fresh login. When sign-out fails, reconnect or retry sign-out
before logging in again. Background restoration and visibility checks do
not count as foreground activity.

Only `401 ACCESS_EXPIRED` triggers renewal on a protected request.
Queries can run once more. Check the latest state before resubmitting
a write. Signs of temporary failure hide the protected page until recovery.

### Changing the owner password

Choose **Change password** above the sidebar footer. Enter the current
password and the new password twice. The new password has a 72-byte limit.
An incorrect current password keeps the session open. A successful change
signs out every tab and revokes other devices at their next authorization
check. If the result is uncertain, sign in with the new password first,
then try the previous one if needed. The app never repeats the change.

### Verification

Run `make web-test-session` at the repository root for the
[deterministic checks](../../docs/12-testing-strategy.md#frontend-session-tests).
See the [M1 browser results](../../docs/23-m1-verification.md#browser-observations)
for the separate HTTPS and cross-tab checks.

## Build

```bash
make web-build
```

Output lands in `web/admin/dist/` (ignored by Git).

## Environment Variables

| Variable               | Default                  | Description                                  |
| ---------------------- | ------------------------ | -------------------------------------------- |
| `VITE_API_BASE_URL`    | `/api`                   | Required same-origin prefix (Vite strips it) |
| `VITE_API_TARGET`      | `http://127.0.0.1:8080`  | link-api address for Vite proxy              |
| `VITE_SHORT_LINK_BASE` | `window.location.origin` | Base URL shown in short link preview         |

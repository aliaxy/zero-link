# Cache And Redirect Design

## Redis Key Design

- `cache:shortLink:id:{id}`: short-link row cached by primary key (goctl model layer).
- `cache:shortLink:code:{code}`: short-link row cached by unique code index (goctl model layer).
- `rl:redirect:ip:{ip}`: per-IP redirect rate counter (go-zero `PeriodLimit`, 20 req/s window).
- `rl:login:ip:{ip}`: per-IP login rate counter (go-zero `PeriodLimit`, 10 req/min window).
- `zl:code:created` (Pub/Sub channel): published by `link-rpc` after every successful short-link creation; subscribers
  update their local cuckoo filter.
- `zl:rt:{hash}`: opaque refresh token entry; value is the administrator ID; TTL 7 days. The raw token is never stored —
  only the SHA-256 hash.
- `zl:rt:user:{adminID}`: SET of all active refresh token hashes for an administrator; TTL 7 days. Used by `RevokeAll`
  to bulk-delete all sessions.

The `cache:shortLink:*` keys are managed by the go-zero goctl cached model. `FindOneByCode` uses a
two-level index cache (code → id → full row). `Update` and `Delete` invalidate both keys automatically.
Custom operations that bypass the generated `Update` or `Delete` (such as soft delete) must invalidate
both keys explicitly.

## Cached Payload

The code index resolves to an ID. The primary cache holds the full row.
Business status and expiration are checked when resolving the row.

## Redirect Flow

1. The API applies a per-IP quota of 20 requests per second. The middleware also
   returns 429 on a limiter error.
2. [RPC resolution](../services/link-rpc/internal/logic/linkservice/resolveshortlinklogic.go)
   returns a miss immediately if the configured local cuckoo filter rejects the code.
3. Otherwise `FindOneByCode` consults the cached model backed by MySQL.
   Missing and soft-deleted rows return 404, disabled rows 403 and expired rows 410.
4. The API responds with 302 and the stored destination in `Location`.
   Only then does middleware attempt to enqueue an [analytics job](07-analytics-design.md).

## Error Mapping

- A request that fails handler parsing returns 400.
- Missing link: `404 Not Found`.
- Deleted link: `404 Not Found`.
- Disabled link: `403 Forbidden`.
- Expired link: `410 Gone`.
- Limiter failure returns 429. Unexpected resolution failures return plain-text 500.

## Cache Expiration

Use the cached model's expiration policy. RPC compares `expire_at` with the
current time even on a cache hit. A cache hit alone cannot authorize a redirect.

## Cache Invalidation

Updates and soft deletes pass both the ID and code keys to the cached model.
[Cleanup](04-storage-design.md#data-retention-policy) commits the archive and
reservation first, then calls `HardDelete` with both keys. Database changes
and Redis eviction are separate. M2 must cover stale reads after eviction failures.

## Performance Boundary

The redirect path must do the minimum work needed to decide the redirect result. Heavy analytics parsing, geographic
lookup, and aggregation run outside the synchronous redirect path.

## Cache Penetration Defence

Cache penetration occurs when repeated requests for non-existent codes hit Redis and MySQL on every request.
`ResolveShortLink` defends against this with an in-process cuckoo filter.

### Cuckoo Filter

The filter lives in `services/link-rpc/pkg/filter` and is loaded at startup:

1. Subscribe to `zl:code:created` before the batch read to reduce the risk of missed updates.
2. Batch-read all `code` values from `short_link` (including soft-deleted rows, which still occupy the unique index).
3. Insert each code into the filter.

On `ResolveShortLink`, the filter is checked before any Redis or MySQL access:

- A miss returns `NotFound` immediately and increments `zerolink_filter_requests_total{result="miss"}`.
- A hit proceeds to the cached model and increments `zerolink_filter_requests_total{result="hit"}`.

### Multi-Instance Synchronisation

Multiple `link-rpc` instances each hold an independent in-process filter. When `CreateShortLink` succeeds, the creating
instance:

1. Inserts the new code into its own filter.
2. Publishes the code to the `zl:code:created` Redis Pub/Sub channel.

Each subscriber inserts received codes into its local filter. A missed message or
failed insertion can leave a committed code absent. That instance can return a
false 404 until the filter is repaired or rebuilt. See the [M2 plan](18-optimization-and-agent-evolution.md).

### Cache Breakdown

Cache breakdown (many concurrent requests for the same valid code on a cache miss) is already handled by go-zero's
internal `syncx.SingleFlight` inside `QueryRowIndexCtx`. No additional fix is needed.

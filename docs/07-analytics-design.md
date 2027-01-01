# Analytics Design

## Write path

After a 302, [API middleware](../services/link-api/internal/middleware/analyticsmiddleware.go)
tries a nonblocking send to a 2,000-job channel. Eight workers call `RecordVisit`
with a three-second timeout per call. Non-302 responses enqueue nothing.
Full queues drop jobs and increment `zerolink_analytics_dropped_total`.
`Stop` closes channels without waiting for worker completion. A 302 therefore
confirms neither delivery to the destination nor a durable visit.

[RecordVisit](../services/link-rpc/internal/logic/analyticsservice/recordvisitlogic.go)
resolves the code and derives the UTC date from the supplied visit time. It falls
back to current UTC time on a parse failure. A missing link produces no event.

1. Hash the client IP with HMAC-SHA256 keyed by `Analytics.IPSalt`. Check for a
   prior event with the same link and hash in the UTC day's half-open interval.
2. Insert `visit_event` with link ID, code, visit time, IP hash, raw User-Agent,
   referer and device category (unknown, bot, mobile or desktop).
3. Upsert `link_daily_stat` by link and day. Increment PV for the visit and
   increment UV only if the lookup indicated a first visit.

## Accounting limitations

The prior lookup, event insert and daily upsert are separate operations.
Concurrent first visits can each increment UV. A lookup error suppresses the UV
increment. An insert error fails the RPC. A failed upsert leaves the event in place,
logs the failure and increments the error metric while returning RPC success.
Compare [M0 observations](21-m0-verification.md) and [Baseline A](benchmarks/baseline-a.md)
before using these numbers. M3 covers deduplication, loss and shutdown.

IP hashes approximate visitors. Shared IPs, changing addresses and salt rotation
affect continuity. Treat hashes, headers, logs and raw events as sensitive.
See [retention](04-storage-design.md#data-retention-policy) for deletion windows.

## Reading statistics

Use the [authenticated stats examples](../tests/httpyac/README.md).
`GET /admin/links/{id}/stats` returns stored daily rows in ascending date order.
Defaults run from 30 days before today through today in UTC. Both dates are
inclusive and may differ by at most 90 days. Missing days have no row.
Poll after a redirect and account for delayed or lost writes.

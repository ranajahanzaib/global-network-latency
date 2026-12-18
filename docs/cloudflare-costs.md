# Cloudflare cost model

## Current costs and implementation status

The repository includes a locally runnable Worker gateway, D1 migrations, R2 bindings and queue handlers. The release workflow can publish bundles to R2. Cloud resources and hosted compute require separate configuration, and there is no project-specific Cloudflare bill or measured usage to report. A future deployment must price the actual workload against Cloudflare's current [Workers pricing](https://developers.cloudflare.com/workers/platform/pricing/), [R2 pricing](https://developers.cloudflare.com/r2/pricing/), [D1 pricing](https://developers.cloudflare.com/d1/platform/pricing/), [Queues pricing](https://developers.cloudflare.com/queues/platform/pricing/), and [Containers pricing](https://developers.cloudflare.com/containers/pricing/). Pricing and included allowances can change; verify the provider pages before making a budget commitment.

## Workload inputs to measure

Build an estimate from observed workload values rather than assuming that a free allowance covers production:

| Area | Inputs to record |
| --- | --- |
| Raw and derived object storage | Average retained GB, object count, ingest growth, lifecycle/retention period, reads, writes, and egress |
| Worker API | Requests by route, CPU time, memory, cache hit rate, and response size |
| D1 | Rows, database size, reads, writes, indexes, and retention |
| Queues | Messages enqueued and delivered, retries, batch sizes, and dead-letter volume |
| Scheduled work | Trigger frequency, retries, and per-run duration |
| Heavy analytics | Container/compute duration, CPU and memory profile, concurrency, and region |
| Delivery | Static asset requests, cache behavior, and bandwidth where separately billed |

GeoCables and RIPE ingestion, historical backfills, and analytical processing should have explicit daily byte, time-window, and compute ceilings. Keep the raw archive ceiling at 5,000,000,000 bytes and the collector's default per-file ceiling at 200,000,000 bytes. Retention and lifecycle settings affect both cost and whether reproducible source provenance remains available.

## Budgeting and controls

Before enabling a hosted profile, record the selected provider plans, price date, workload assumptions, expected monthly usage, and uncertainty range. Set service alerts and practical limits for query windows, retries, backfills, object retention, and scheduled compute. Load test representative API responses and ingestion sizes; extrapolate from measured data rather than dashboard traffic guesses. Revisit the estimate after the first observed billing period. This guide intentionally makes no numerical estimate because there is no deployed workload or usage history to anchor one.

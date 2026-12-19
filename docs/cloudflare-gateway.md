# Cloudflare gateway and metadata

The gateway in `apps/worker/` uses D1 for the dataset registry, runs,
checkpoints and snapshot metadata. R2 holds raw inputs and compute outputs.
The queue advances each run through ingestion, normalization, enrichment,
analytics, reconciliation and publication. Publication updates the active
snapshot and checkpoint in a D1 transaction after checking the output objects.

## Local development

From the repository root, install dependencies and run the local smoke check.

```sh
cd apps/worker
pnpm install --frozen-lockfile
cd ../..
make worker-check
make worker-smoke
```

The smoke check starts two local Workers with isolated temporary D1, R2 and
queue state. It uses a synthetic daily fixture and a fixture processor to
exercise the full queue sequence. It does not validate a production compute
service or fetch public measurements. Ports 8787, 8788, 9230 and 9231 must be
available.

For interactive development, apply migrations with Wrangler from
`apps/worker` and start `pnpm dev`. Configure `ADMIN_TOKEN` and
`COMPUTE_TOKEN` in an ignored `.dev.vars` file beside the Wrangler config.
Set `COMPUTE_URL` to the compute origin and use `ENVIRONMENT=local` for
loopback compute access. Local mode uses `fixtures/daily.csv` in the local R2
bucket for the daily dataset. Seed it with
`wrangler r2 object put observatory-artifacts/fixtures/daily.csv --local --file ../../infra/cloudflare/fixtures/daily.csv --config ../../infra/cloudflare/wrangler.jsonc`.
Use the smoke script as a complete example of local bindings and commands.

## API

`GET /health` checks D1 connectivity. `GET /api/v1/<endpoint>` serves
published JSON from R2 and caches it by snapshot ID. Supported endpoint names
are listed in `apps/worker/src/pipeline.ts`. The optional `dataset` parameter
selects a registered dataset and defaults to `geocables-daily`. Filtered
requests and endpoints without a published object are delegated to the
configured compute origin. Missing snapshots or unavailable compute return 503.
The gateway validates supported query parameters and bounds date ranges and
page sizes. It forwards the selected dataset and snapshot in
`X-Observatory-Dataset` and `X-Observatory-Snapshot` headers.

Authenticated requests use `Authorization: Bearer <ADMIN_TOKEN>`.

- `POST /admin/runs` accepts `{"datasetId":"geocables-daily"}`. Atlas
  datasets also require `parameters` containing a numeric `measurementId`
  and UTC `start` and `stop` timestamps within seven days.
- `GET /admin/runs/<id>` returns the run status.
- `POST /admin/runs/<id>/resume` requeues the first incomplete stage.

Queue messages are retried and then sent to the dead letter queue. A run can
be resumed after correcting the cause. Only one queued or processing run is
allowed per dataset. Raw downloads require a content length and are limited
to 100 MB each. D1 reserves raw bytes against the 5 GB archive ceiling before
upload. Reservations are conservative and remain after failures. Operators must
reconcile reservations with R2 before removing archived inputs and reclaiming
capacity.

## Compute contract

Configure a trusted HTTPS origin in `COMPUTE_URL` and set `COMPUTE_TOKEN`
as a Worker secret. The gateway posts to `/jobs` with a bearer token and a
JSON body containing `runId`, `datasetId`, `stage`, `inputKey`,
`outputPrefix` and `idempotencyKey`. The service must honor the idempotency
key, read and write the same R2 bucket, and return only after its output is
durable. Return JSON with `outputKey` under `runs/<runId>/`. Analytics
returns an `artifacts` object mapping supported endpoint names to R2 keys
under the same prefix. Reconciliation may return replacement `artifacts`
and an `incidents` array of objects with `id` and `summary` fields.
Published API objects must follow the shared API contracts. The service must
also handle the delegated GET requests described above and enforce the
requested snapshot. The local fixture processor is for smoke checks only.

## Deployment

Replace the placeholder D1 database ID in
`infra/cloudflare/wrangler.jsonc` with the provisioned database ID. Create the
named R2 bucket and queues, configure the compute origin, and set
`ADMIN_TOKEN` and `COMPUTE_TOKEN` using Wrangler secrets. Apply remote D1
migrations before deploying. The repository does not provision these resources
or deploy them automatically. Keep credentials out of configuration files.

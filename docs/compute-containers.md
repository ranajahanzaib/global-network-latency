# Local compute containers

The Compose profile builds one non-root image containing the Go API and collectors, Rust analysis binaries, and the Python DuckDB tools. The API reads a shared named volume; one-shot compute commands write to it. The API port is published on loopback only. This profile does not provision hosted infrastructure.

From the repository root, with Docker and Compose installed:

```sh
make compute-build
make compute-up
curl http://127.0.0.1:8787/health
```

Set `API_PORT` to change the host port. `docker compose -f infra/docker/compose.yaml down` stops the API and retains the `snapshots` volume. Adding `--volumes` permanently removes its contents. Keep the volume private and back it up before removal.

## Run a pipeline

The following offline example uses a small synthetic fixture. It exercises normalization, Rust analysis, and DuckDB without fetching source data:

```sh
docker compose -f infra/docker/compose.yaml run --rm \
  -v "$PWD/infra/docker/fixtures:/fixtures:ro" compute \
  geocables -input /fixtures/daily.csv -dataset daily -out /data
```

The collector prints the normalized path. Substitute that path for `INPUT` below. Use a distinct eight-digit date for each analysis report; the API selects the latest matching report name.

```sh
docker compose -f infra/docker/compose.yaml run --rm compute \
  analyze /data/normalized/INPUT.csv /data/analysis/20261216.json
docker compose -f infra/docker/compose.yaml run --rm compute \
  duckdb /data/normalized/INPUT.csv /data/analysis/duckdb-coverage-20261216.json
curl http://127.0.0.1:8787/api/v1/overview
curl http://127.0.0.1:8787/api/v1/coverage
```

For a bounded public snapshot, run `compute geocables -dataset daily -out /data` instead. RIPE collection requires an existing measurement ID and a finite window of at most seven days, for example `compute ripe -kind ping -measurement-id ID -start START -stop STOP -out /data`. Supply real values explicitly. The collectors retain their normal byte limits and the 5 GB raw archive ceiling.

Use `compute help` to list the available commands: `api`, `geocables`, `ripe`, `analyze`, `paths`, `exit-networks`, `duckdb`, `sql`, `parquet`, and `compare`. Paths refer to the container filesystem. For `parquet`, pass `--out /data/parquet` to keep output on the volume.

For a direct DuckDB query, mount a directory containing a SQL file and run:

```sh
docker compose -f infra/docker/compose.yaml run --rm \
  -v "$PWD/queries:/queries:ro" compute sql /queries/coverage.sql --limit 1000
```

The runner accepts one `SELECT`, returns JSON with column names and rows, and reports truncation. Queries are limited to 64 KiB and 10,000 result rows, with a 1 GB DuckDB memory limit and four threads. Extension downloads are disabled. The query may read files accessible inside the container, including the mounted snapshot volume.

## Smoke check

`make compute-smoke` builds the image, processes the synthetic fixture, starts the API, checks the overview and coverage responses, and removes its isolated containers and volume. Building requires access to the image and package registries. The same check runs in CI.

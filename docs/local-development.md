# Local development

Install Go, Rust with Cargo, Node.js, pnpm, Python 3, and uv. See the
[README](../README.md#prerequisites) for tool versions. No production credentials
are needed.

Run `make setup` from the repository root. The bootstrap script checks the
tools, installs locked dependencies, creates `web/.env.local` if absent,
creates data directories, applies local SQLite registry migrations, downloads
a bounded current GeoCables daily snapshot, and runs initial Rust analytics.
It records the source manifest and report paths in
`data/local/bootstrap.sqlite3`. Existing environment files are preserved.
The default download limit is 100 MB, with the collector's 5 GB cumulative
raw archive ceiling. A larger upstream snapshot causes setup to fail safely.

Run `make dev` to start the application. For a local production build and
loopback-only server, run `make deploy`. This command does not publish to a
hosting provider.

Set `DATA_DIR` and `DEV_MAX_BYTES` as shell or Make variables to customize
bootstrap, for example `make setup DATA_DIR=data/dev DEV_MAX_BYTES=80000000`.
If an environment file already exists, ensure its `OBSERVATORY_DATA_DIR`
points to the same directory. The application resolves relative paths from
`web/`. Other Make targets default to `data`; pass `DATA_DIR` where supported.

To retrieve a date-bounded historical snapshot from a public mirror, use
`make backfill SOURCE=zenodo DATASET=daily START=2026-06-02 STOP=2026-11-21`
or select `SOURCE=huggingface` for data published there. The available datasets
and date ranges vary by mirror and are checked against the source manifest.
To normalize an existing raw CSV without downloading it, use
`make backfill DATASET=daily INPUT=data/raw/snapshot.csv`. See
[ingestion](ingestion.md) for source coverage and archive limits.

## Workspace pages

The navigation includes country coverage, observed paths, route changes,
anomaly candidates, incidents, exit networks, source comparison, replay,
probes, data quality, methodology and browser preferences. Detail links open
the corresponding evidence or country coverage. Pages read local artifacts by
default or use the Go API when `OBSERVATORY_API_URL` is configured.

The exit network view reads `data/analysis/exit-networks.json`, produced by
the [exit network analyzer](exit-networks.md). Path views require
`data/analysis/path-analysis.json`. Missing reports are displayed as
unavailable. Country coverage does not establish probe coordinates.

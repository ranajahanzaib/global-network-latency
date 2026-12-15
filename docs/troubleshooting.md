# Troubleshooting

## General checks

Run commands from the repository root. Install frontend packages with pnpm, research packages with uv, and Rust dependencies with Cargo; do not hand-edit generated lockfile versions. Generated datasets and reports belong under ignored `data/` and are not included in a fresh checkout.

## Common problems

| Symptom | Checks and response |
| --- | --- |
| `make setup` fails in the web directory | Confirm pnpm is installed and use `pnpm install --frozen-lockfile` from `web/`. Do not switch package managers or edit the lockfile by hand. |
| Python command cannot import a package | Run it through `uv run --project research ...` or re-run `uv sync --project research` from the repository root. |
| GeoCables collector rejects the CSV schema | The adapter requires the current published columns, including `probe_id` and `probe_country`. Confirm the source snapshot and its manifest; older snapshots without stable IDs are intentionally rejected. |
| Collector reports too many rejected rows | Inspect the collector summary and source snapshot. The run refuses snapshots with more than 1% rejected rows; do not treat a partial normalization as a complete dataset. |
| Collector refuses a download due to size | Check the raw archive total and per-file limit. Use a smaller `-max-bytes` for bounded work or review and explicitly manage local retention; do not bypass the 5 GB archive ceiling. |
| RIPE collection has no results or invalid range | Use an existing public measurement ID and a finite interval no longer than seven days. For country/day comparison, collect with explicit probe IDs so country metadata is available. |
| Rust analysis says there are no normalized observations | Verify the input path and that the CSV contains normalized rows. The command requires non-empty input and writes its report only after successful analysis. |
| No anomaly candidates appear | Check that each path has at least five earlier eligible daily medians and that current days have at least five source samples. The method uses daily aggregates and fixed documented defaults; no candidate does not prove normal service. |
| Cross-source report has zero matched country-days | Confirm selected target labels, overlapping UTC dates, two-letter probe-country metadata, and usable RTT values in both files. Cohorts are compared by country/day, not paired by probe. |
| Evaluation reports too few eligible series | Each qualifying path needs at least five history points and two held-out dates under the selected holdout fraction. A short snapshot cannot support the experiment. |
| Web page shows unavailable data | The app reads generated local artifacts. Run the relevant bounded collection/normalization/analysis commands and check the artifact path; the dashboard does not fetch live data. |
| API or web server port is already in use | Stop the existing process or choose a different local API address using `API_ADDR`; keep the API loopback-bound unless separately secured. |
| Parquet `latest.json` points to missing data | Inspect `data/parquet/latest.json`, confirm the referenced timestamped directory and manifest exist, then follow the verified local restore steps in [deployment and rollback](deployment.md). |

## Reporting a reproducible issue

Include the command, operating system, relevant tool versions, sanitized error output, input source kind and snapshot manifest, and whether the issue reproduces on a small bounded sample. Do not attach raw RIPE results without checking that their source-address fields and retention terms are appropriate to share. Never include API tokens or Cloudflare credentials in issue reports.

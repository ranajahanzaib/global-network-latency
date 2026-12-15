# Deployment and rollback

## Current state

The supported profile is local development. The Next.js application renders local artifacts; the optional Go API serves existing artifacts on loopback by default. There is no production deployment configuration, hosted API, remote artifact publication, database migration system, or automated release workflow in this repository. The Cloudflare and container profiles described in `PLAN.md` are plans, not available deployment targets.

Build locally with the repository's package managers:

```sh
make setup
make lint
make test
make build
```

Start the web application with `make dev`. To use the optional local API, run `make api` in one terminal and `make dev-api` in another. Keep the API bound to loopback unless you have separately configured appropriate network controls. Do not expose raw snapshots or API endpoints publicly without reviewing privacy, licensing, and access requirements.

## Code release and rollback

The local `make deploy` command builds and starts the web application on loopback. There is no hosted deploy command or automatic code rollback today. For a future hosted release, deploy only a reviewed commit whose required CI and build checks passed, record the commit SHA, and retain the prior known-good release. Roll back by redeploying that exact prior commit through the hosting provider's release mechanism. Do not rewrite shared Git history to undo a deployment; use a reviewed revert commit when the repository history itself needs correction. After rollback, verify the deployed revision and the application's health using the hosting provider's actual checks. These are release procedures to implement for a hosting target, not currently executable repository commands.

## Analytical snapshot rollback

The versioned Parquet exporter creates a timestamped `snapshot-*` directory containing Parquet data and `manifest.json`, then updates `latest.json` via a temporary file and atomic rename. This is a local filesystem pointer, not a remote publication or multi-writer transaction protocol.

To restore a previous local Parquet snapshot, first stop readers and writers that use the output directory. Inspect the candidate snapshot's manifest and confirm its source filename, SHA-256, observation range, record count, and tables. Ensure its directory still exists. Then write a temporary pointer in `data/parquet/` and atomically replace `latest.json`:

```sh
python - <<'PY'
import json
import os
from pathlib import Path

root = Path("data/parquet")
snapshot = "snapshot-YYYYMMDDTHHMMSS.ffffffZ"  # choose an existing, verified directory
manifest = root / snapshot / "manifest.json"
if not manifest.is_file():
    raise SystemExit(f"missing manifest: {manifest}")
with manifest.open(encoding="utf-8") as stream:
    details = json.load(stream)
if not details.get("records_written") or not details.get("source_sha256"):
    raise SystemExit("manifest is missing required provenance")
temporary = root / ".latest.json.rollback.tmp"
temporary.write_text(json.dumps({"snapshot": snapshot, "manifest": f"{snapshot}/manifest.json"}, indent=2) + "\n", encoding="utf-8")
os.replace(temporary, root / "latest.json")
print(f"latest now points to {snapshot}; review {manifest}")
PY
```

Replace the example name with the exact verified snapshot directory. This changes only the local pointer; it does not delete the newer snapshot or restore any hosted state. Re-run the consuming report or API check against the restored snapshot and record which manifest was selected. Keep source snapshots and manifests so provenance remains available.

The Rust analytics command also replaces its JSON report only after writing a complete temporary file. To revert such a report, keep a separately copied prior report and restore it while readers are stopped, using a same-filesystem temporary file and atomic rename. No snapshot retention or rollback command is currently provided.

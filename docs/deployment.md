# Deployment and rollback

## Current state

The local profile and a Docker Compose compute profile are available. The Next.js application renders local artifacts; the optional Go API serves existing artifacts on loopback by default. The optional automated release profile below requires separately configured hosting and credentials. See [compute containers](compute-containers.md) for the local container workflow.

Build locally with the repository's package managers:

```sh
make setup
make lint
make test
make build
```

Start the web application with `make dev`. To use the optional local API, run `make api` in one terminal and `make dev-api` in another. Keep the API bound to loopback unless you have separately configured appropriate network controls. Do not expose raw snapshots or API endpoints publicly without reviewing privacy, licensing, and access requirements.

## Code release and rollback

The local `make deploy` command builds and starts the web application on loopback. The optional production workflow below supports redeploying a reviewed commit and restoring the previous release on failed startup. For a future hosted release, deploy only a reviewed commit whose required CI and build checks passed, record the commit SHA, and retain the prior known-good release. Roll back by redeploying that exact prior commit through the hosting provider's release mechanism. Do not rewrite shared Git history to undo a deployment; use a reviewed revert commit when the repository history itself needs correction. After rollback, verify the deployed revision and the application's health using the hosting provider's actual checks. These are release procedures to implement for a hosting target, not currently executable repository commands.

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

## Automated releases

The workflows provide an optional production profile using a Linux host with
Docker Compose and a private R2 bucket. They require configuration before
scheduled publication or deployment can succeed.

### Snapshot publication

`Publish analytical snapshot` runs daily at 06:35 UTC and can be dispatched
from `main`. It collects the current bounded GeoCables daily snapshot. Set
`RIPE_PING_ID` and `RIPE_TRACE_ID` repository variables to existing public
measurement IDs to collect the last 24 hours of Atlas results. The optional
`RIPE_PROBE_IDS` variable selects probes. Missing IDs skip their respective
collection. A configured collection failure stops publication.

The workflow generates the Rust latency report, DuckDB coverage report and,
when configured, traceroute analysis. It packages normalized observations,
source manifests and reports, excluding raw responses. Review the contents
and licensing before enabling publication. Normalized traceroute data can
include responding IP addresses. Keep the bucket private and apply an
appropriate retention policy.

The `snapshot-storage` environment requires variables `R2_ENDPOINT`
(`https://<account-id>.r2.cloudflarestorage.com`) and `R2_BUCKET`, plus
secrets `R2_ACCESS_KEY_ID` and `R2_SECRET_ACCESS_KEY` scoped to that bucket.
The publisher uploads a content addressed bundle, downloads and verifies its
SHA-256, then replaces `snapshots/latest.json` in one object write. A failed
collection, analysis or upload leaves the previous pointer in place.
[Cloudflare R2 S3 access](https://developers.cloudflare.com/r2/examples/aws/aws-cli/)
supports the AWS CLI used here.

To roll back data, dispatch `Roll back analytical snapshot` on `main` with
the SHA-256 from a previously published bundle. The workflow downloads and
verifies the bundle before updating the pointer. Publication and rollback
share a concurrency group. Retain the versioned objects needed for rollback.

### Production host

Configure a Linux host with Docker Engine, Compose, SSH, GNU core utilities
and `flock`. The deployment account needs access to Docker and read access
to the private container registry. Authenticate Docker on the host with a
read-only registry credential. Place a TLS reverse proxy in front of the
loopback web port, 3000 by default. The API is private to the Compose network.

Create a GitHub environment named `production`, preferably with required
reviewers. Configure the same R2 variables and read-only R2 credentials there.
Add secrets `SSH_TARGET` (user@host), `SSH_PRIVATE_KEY` and
`SSH_KNOWN_HOSTS` with the verified host key entry. Restrict environment
deployment branches to `main`. The workflow also needs permission to publish
packages to the repository container registry.

After a successful snapshot publication or rollback, `Deploy production`
builds images and requests the production environment approval. It requires
a successful CI run for the selected commit on `main`. Dispatch it from
`main` to redeploy or to roll back code using the full SHA of a previously
successful main commit that contains the release tooling. The host pulls
both images, starts the services, and waits for health checks. If startup
fails, it attempts to restore the previous Compose release. Releases and
snapshots are retained under `~/observatory/` for recovery.

Verify the deployment in the workflow logs and through the reverse proxy.
If no previous release exists, a failed first deployment requires host
inspection. Remove old staging directories and retained snapshots only after
confirming they are no longer needed. The workflows do not provision a host,
bucket, proxy or credentials.

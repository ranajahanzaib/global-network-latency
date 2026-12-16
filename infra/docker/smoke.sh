#!/bin/sh
set -eu

root=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
scratch=$(mktemp -d /tmp/pathwatch-smoke-XXXXXXXX)
project=$(basename "$scratch" | tr '[:upper:]' '[:lower:]')
export COMPUTE_IMAGE="$project:local" API_PORT=0

compose() {
  docker compose --project-name "$project" --file "$root/infra/docker/compose.yaml" --profile tools "$@"
}

cleanup() {
  compose down --volumes --remove-orphans >/dev/null 2>&1 || true
  docker image rm "$COMPUTE_IMAGE" >/dev/null 2>&1 || true
  rmdir "$scratch" 2>/dev/null || true
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

compose build api
compose run --rm -T --no-deps \
  -v "$root/infra/docker/fixtures:/fixtures:ro" --entrypoint /bin/sh compute -ec '
    compute geocables -input /fixtures/daily.csv -dataset daily -out /data
    set -- /data/normalized/geocables-latency-daily-*.csv
    test "$#" -eq 1 && test -f "$1"
    compute analyze "$1" /data/analysis/20261216.json
    compute duckdb "$1" /data/analysis/duckdb-coverage-20261216.json
    compute sql /fixtures/coverage.sql > /tmp/query.json
    python -c '\''import json; assert json.load(open("/tmp/query.json"))["rows"] == [[3]]'\''
    compute ripe -h >/dev/null 2>&1
    test -x /usr/local/bin/analyze_traceroutes
    test -x /usr/local/bin/analyze_exit_networks
  '
compose up --no-build --wait --wait-timeout 90 api
compose exec -T api python -c '
import json
import urllib.request

for endpoint, count in (("overview", "observations_read"), ("coverage", "rows")):
    with urllib.request.urlopen("http://127.0.0.1:8787/api/v1/" + endpoint, timeout=10) as response:
        data = json.load(response)["data"]
    assert data["summary"][count] == 3, (endpoint, data["summary"])
print("Compute smoke check passed")
'

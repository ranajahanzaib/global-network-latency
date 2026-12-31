#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../apps/worker"
state=$(mktemp -d)
gateway_pid=""
compute_pid=""
cleanup() {
  [[ -z "$gateway_pid" ]] || kill "$gateway_pid" 2>/dev/null || true
  [[ -z "$compute_pid" ]] || kill "$compute_pid" 2>/dev/null || true
  wait 2>/dev/null || true
  rm -rf "$state"
}
trap cleanup EXIT
export WRANGLER_LOG_PATH="$state/logs" WRANGLER_SEND_METRICS=false WRANGLER_HIDE_BANNER=true CI=true
export WRANGLER_REGISTRY_PATH="$state/registry" WRANGLER_CI_DISABLE_CONFIG_WATCHING=true
wrangler=./node_modules/.bin/wrangler
config=../../infra/cloudflare/wrangler.jsonc
"$wrangler" d1 migrations apply DB --config "$config" --local --persist-to "$state" > "$state/migrations.log" 2>&1
"$wrangler" r2 object put observatory-artifacts/fixtures/daily.csv --config "$config" --local --persist-to "$state" --file ../../infra/cloudflare/fixtures/daily.csv > "$state/seed.log" 2>&1
"$wrangler" dev --config ../../infra/cloudflare/wrangler.compute.local.jsonc --local --persist-to "$state" --port 8788 --inspector-port 9230 > "$state/compute.log" 2>&1 &
compute_pid=$!
compute_ready=0
for attempt in $(seq 1 60); do
  if ! kill -0 "$compute_pid" 2>/dev/null; then cat "$state/compute.log" >&2; exit 1; fi
  if curl -s -o /dev/null http://127.0.0.1:8788/; then compute_ready=1; break; fi
  sleep 1
done
if [[ "$compute_ready" != 1 ]]; then cat "$state/compute.log" >&2; exit 1; fi
"$wrangler" dev --config "$config" --local --persist-to "$state" --port 8787 --inspector-port 9231 \
  --var ENVIRONMENT:local --var COMPUTE_URL:http://127.0.0.1:8788 \
  --var ADMIN_TOKEN:local-admin-token --var COMPUTE_TOKEN:local-compute-token > "$state/gateway.log" 2>&1 &
gateway_pid=$!
for attempt in $(seq 1 60); do
  if ! kill -0 "$gateway_pid" 2>/dev/null || ! kill -0 "$compute_pid" 2>/dev/null; then
    cat "$state/gateway.log" "$state/compute.log" >&2; exit 1
  fi
  if curl -fsS http://127.0.0.1:8787/health >/dev/null 2>&1 && curl -s -o /dev/null http://127.0.0.1:8788/; then break; fi
  sleep 1
done
run=$(curl -fsS -X POST http://127.0.0.1:8787/admin/runs -H 'Authorization: Bearer local-admin-token' \
  -H 'Content-Type: application/json' -d '{"datasetId":"geocables-daily"}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["runId"])')
for attempt in $(seq 1 90); do
  status=$(curl -fsS "http://127.0.0.1:8787/admin/runs/$run" -H 'Authorization: Bearer local-admin-token' | python3 -c 'import json,sys; print(json.load(sys.stdin)["status"])')
  if [[ "$status" == published ]]; then
    curl -fsS http://127.0.0.1:8787/api/v1/sources | python3 -c 'import json,sys; assert json.load(sys.stdin)["warnings"] == ["Synthetic local fixture"]'
    curl -fsS http://127.0.0.1:8787/api/v1/sources >/dev/null
    echo "Local gateway and queue pipeline completed"
    exit 0
  fi
  if [[ "$status" == failed ]]; then break; fi
  sleep 1
done
cat "$state/gateway.log" "$state/compute.log" >&2
exit 1

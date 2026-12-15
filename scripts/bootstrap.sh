#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

for tool in go cargo rustc node pnpm uv python3; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "Missing prerequisite: $tool" >&2
    exit 1
  fi
done

data_dir=$(python3 -c 'from pathlib import Path; import sys; print(Path(sys.argv[1]).resolve())' "${DATA_DIR:-data}")
max_bytes="${DEV_MAX_BYTES:-100000000}"
if [[ ! "$max_bytes" =~ ^[0-9]+$ ]] || (( max_bytes < 1 || max_bytes > 200000000 )); then
  echo "DEV_MAX_BYTES must be between 1 and 200000000" >&2
  exit 1
fi

(cd packages/contracts && pnpm install --frozen-lockfile)
(cd web && pnpm install --frozen-lockfile)
uv sync --project research --frozen
go mod download
(cd analytics && cargo fetch --locked)

if [[ ! -e web/.env.local ]]; then
  python3 - "$data_dir" <<'PYENV'
import json, sys
from pathlib import Path
example = Path(".env.example").read_text()
Path("web/.env.local").write_text(example.replace("OBSERVATORY_DATA_DIR=../data", "OBSERVATORY_DATA_DIR=" + json.dumps(sys.argv[1])))
PYENV
fi
mkdir -p "$data_dir"/{raw,normalized,analysis,parquet,local}
python3 scripts/dev_database.py "$data_dir/local/bootstrap.sqlite3"

# The collector enforces the byte limit and cumulative raw archive ceiling.
output=$(go run ./cmd/geocables-collect -dataset daily -out "$data_dir" -max-bytes "$max_bytes")
printf '%s\n' "$output"
normalized=$(printf '%s\n' "$output" | sed -n 's/^normalized: //p')
manifest=$(printf '%s\n' "$output" | sed -n 's/^manifest: //p')
if [[ -z "$normalized" || -z "$manifest" || ! -f "$normalized" || ! -f "$manifest" ]]; then
  echo "Collector did not produce the expected artifacts" >&2
  exit 1
fi
report="$data_dir/analysis/$(date -u +%Y%m%d).json"
(cd analytics && cargo run --locked --bin analyze -- "$normalized" "$report")
python3 scripts/dev_database.py "$data_dir/local/bootstrap.sqlite3" --manifest "$manifest" --report "$report"
echo "Setup complete. Start the application with make dev."

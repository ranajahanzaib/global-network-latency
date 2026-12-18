.PHONY: setup backfill deploy exit-networks dev dev-api api ingest ingest-ripe normalize analytics paths inspect compare-sources parquet evaluate evaluate-snapshot build lint test compute-build compute-up compute-smoke
DATASET ?= daily
INPUT ?=
SOURCE ?=
START ?=
STOP ?=
OUTPUT ?= data/analysis/report.json
DATA_DIR ?= data
API_ADDR ?= 127.0.0.1:8787
RIPE_KIND ?= ping
RIPE_MEASUREMENT_ID ?=
RIPE_START ?=
RIPE_STOP ?=
PARQUET_KIND ?= geocables-daily
GEO_INPUT ?=
RIPE_INPUT ?=

setup:
	DATA_DIR="$(DATA_DIR)" ./scripts/bootstrap.sh

dev:
	cd web && pnpm dev

dev-api:
	cd web && OBSERVATORY_API_URL=http://$(API_ADDR) pnpm dev

api:
	go run ./cmd/analytics-api -data "$(DATA_DIR)" -listen "$(API_ADDR)"

ingest:
	go run ./cmd/geocables-collect -dataset $(DATASET)

ingest-ripe:
	@test -n "$(RIPE_MEASUREMENT_ID)" || (echo "Set RIPE_MEASUREMENT_ID to an existing public measurement ID"; exit 2)
	@test -n "$(RIPE_START)" -a -n "$(RIPE_STOP)" || (echo "Set RIPE_START and RIPE_STOP to a maximum 7-day RFC3339 or Unix window"; exit 2)
	go run ./cmd/ripe-collect -kind $(RIPE_KIND) -measurement-id $(RIPE_MEASUREMENT_ID) -start "$(RIPE_START)" -stop "$(RIPE_STOP)"

backfill:
	@if [ -n "$(INPUT)" ]; then \
		$(MAKE) normalize DATASET="$(DATASET)" INPUT="$(INPUT)"; \
	else \
		test -n "$(SOURCE)" -a -n "$(START)" -a -n "$(STOP)" || (echo "Set SOURCE=zenodo or huggingface, START=YYYY-MM-DD, and STOP=YYYY-MM-DD"; exit 2); \
		go run ./cmd/geocables-collect -source "$(SOURCE)" -dataset "$(DATASET)" -start "$(START)" -stop "$(STOP)" -out "$(DATA_DIR)"; \
	fi

normalize:
	@test -n "$(INPUT)" || (echo "Set INPUT to an existing raw CSV snapshot"; exit 2)
	go run ./cmd/geocables-collect -dataset $(DATASET) -input "$(INPUT)"

analytics:
	@test -n "$(INPUT)" || (echo "Set INPUT to a normalized daily-latency CSV"; exit 2)
	cd analytics && cargo run --release --bin analyze -- "../$(INPUT)" "../$(OUTPUT)" $(INCIDENT_ARGS)

exit-networks:
	@test -n "$(INPUT)" || (echo "Set INPUT to normalized GeoCables exit-network JSONL"; exit 2)
	cd analytics && cargo run --release --locked --bin analyze_exit_networks -- "../$(INPUT)" "../$(OUTPUT)" $(if $(BEFORE),--before "$(BEFORE)") $(if $(AFTER),--after "$(AFTER)")

paths:
	@test -n "$(INPUT)" || (echo "Set INPUT to normalized RIPE traceroute JSONL"; exit 2)
	cd analytics && cargo run --release --bin analyze_traceroutes -- "../$(INPUT)" "../$(OUTPUT)"

inspect:
	@test -n "$(INPUT)" || (echo "Set INPUT to a normalized daily-latency CSV"; exit 2)
	uv run --project research python research/inspect_snapshot.py "$(INPUT)" "$(OUTPUT)"

compare-sources:
	@test -n "$(GEO_INPUT)" || (echo "Set GEO_INPUT to a normalized GeoCables daily-latency CSV"; exit 2)
	@test -n "$(RIPE_INPUT)" || (echo "Set RIPE_INPUT to a country-enriched RIPE ping JSONL"; exit 2)
	uv run --project research python research/compare_sources.py "$(GEO_INPUT)" "$(RIPE_INPUT)" "$(OUTPUT)" $(if $(METADATA),--metadata "$(METADATA)")

parquet:
	@test -n "$(INPUT)" || (echo "Set INPUT to one normalized snapshot"; exit 2)
	uv run --project research python research/build_parquet.py $(PARQUET_KIND) "$(INPUT)" --out data/parquet

evaluate:
	cd analytics && cargo test

evaluate-snapshot:
	@test -n "$(INPUT)" || (echo "Set INPUT to a normalized daily-latency CSV"; exit 2)
	uv run --project research python research/evaluate_detectors.py "$(INPUT)" data/analysis/detector-evaluation.json

deploy:
	cd web && pnpm build && pnpm start --hostname 127.0.0.1

compute-build:
	docker compose -f infra/docker/compose.yaml build api

compute-up:
	docker compose -f infra/docker/compose.yaml up -d --no-build api

compute-smoke:
	./infra/docker/smoke.sh

build:
	cd web && pnpm build
	cd analytics && cargo build --release
	mkdir -p build
	go build -o build/geocables-collect ./cmd/geocables-collect
	go build -o build/ripe-collect ./cmd/ripe-collect
	go build -o build/analytics-api ./cmd/analytics-api

lint:
	test -z "$$(gofmt -l cmd internal packages/contracts)"
	cd packages/contracts && pnpm check
	cd web && pnpm lint
	cd analytics && cargo fmt --check

test:
	go test ./...
	cd analytics && cargo test
	cd packages/contracts && pnpm test
	uv run --project research python -m unittest discover -s research

.PHONY: worker-check worker-smoke worker-dev
worker-check:
	cd apps/worker && pnpm typecheck

worker-smoke:
	./infra/cloudflare/smoke.sh

worker-dev:
	cd apps/worker && pnpm dev

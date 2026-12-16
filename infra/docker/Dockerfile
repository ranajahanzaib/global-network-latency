# syntax=docker/dockerfile:1
FROM golang:1.27-bookworm AS go-build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY packages/contracts ./packages/contracts
RUN mkdir -p /out \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/analytics-api ./cmd/analytics-api \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/geocables-collect ./cmd/geocables-collect \
 && CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/ripe-collect ./cmd/ripe-collect

FROM rust:1-bookworm AS rust-build
WORKDIR /src/analytics
COPY analytics/Cargo.toml analytics/Cargo.lock ./
COPY analytics/src ./src
RUN cargo build --release --locked --bins

FROM ghcr.io/astral-sh/uv:python3.12-bookworm-slim AS runtime
ENV UV_PROJECT_ENVIRONMENT=/opt/research-venv \
    UV_PYTHON_DOWNLOADS=never \
    PATH="/opt/research-venv/bin:/usr/local/bin:$PATH" \
    PYTHONDONTWRITEBYTECODE=1 \
    HOME=/tmp \
    OBSERVATORY_DATA_DIR=/data
WORKDIR /app
COPY research/pyproject.toml research/uv.lock ./research/
RUN uv sync --locked --no-dev --project /app/research \
 && mkdir -p /data/raw /data/normalized /data/analysis /data/parquet \
 && chown -R 10001:10001 /data
COPY research/inspect_snapshot.py research/build_parquet.py research/compare_sources.py research/source_validation.py research/query.py ./research/
COPY --from=go-build /out/ /usr/local/bin/
COPY --from=rust-build /src/analytics/target/release/analyze /usr/local/bin/analyze
COPY --from=rust-build /src/analytics/target/release/analyze_traceroutes /usr/local/bin/analyze_traceroutes
COPY --from=rust-build /src/analytics/target/release/analyze_exit_networks /usr/local/bin/analyze_exit_networks
COPY --chmod=755 infra/docker/entrypoint.sh /usr/local/bin/compute
USER 10001:10001
EXPOSE 8787
ENTRYPOINT ["/usr/local/bin/compute"]
CMD ["help"]

#!/bin/sh
set -eu

command=${1:-help}
if [ "$#" -gt 0 ]; then shift; fi
case "$command" in
  api) exec analytics-api "$@" ;;
  geocables) exec geocables-collect "$@" ;;
  ripe) exec ripe-collect "$@" ;;
  analyze) exec analyze "$@" ;;
  paths) exec analyze_traceroutes "$@" ;;
  exit-networks) exec analyze_exit_networks "$@" ;;
  duckdb) exec python /app/research/inspect_snapshot.py "$@" ;;
  sql) exec python /app/research/query.py "$@" ;;
  parquet) exec python /app/research/build_parquet.py "$@" ;;
  compare) exec python /app/research/compare_sources.py "$@" ;;
  help)
    echo 'Usage: compute {api|geocables|ripe|analyze|paths|exit-networks|duckdb|sql|parquet|compare} [arguments...]'
    ;;
  *) echo "Unknown compute command: $command" >&2; exit 2 ;;
esac

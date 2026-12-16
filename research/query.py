"""Run one bounded, read-only DuckDB SELECT from a local SQL file."""
from __future__ import annotations

import argparse
import json
from pathlib import Path

import duckdb

MAX_QUERY_BYTES = 65_536
MAX_ROWS = 10_000


def run_query(sql: str, limit: int = 1000) -> dict[str, object]:
    if not 1 <= limit <= MAX_ROWS:
        raise ValueError(f"limit must be between 1 and {MAX_ROWS}")
    if len(sql.encode("utf-8")) > MAX_QUERY_BYTES:
        raise ValueError("query exceeds the 65536 byte limit")
    connection = duckdb.connect(":memory:", config={
        "memory_limit": "1GB",
        "threads": "4",
        "autoload_known_extensions": "false",
        "autoinstall_known_extensions": "false",
    })
    try:
        statements = connection.extract_statements(sql)
        if len(statements) != 1 or statements[0].type != duckdb.StatementType.SELECT:
            raise ValueError("query must contain exactly one SELECT statement")
        result = connection.execute(sql)
        columns = [column[0] for column in result.description]
        rows = result.fetchmany(limit + 1)
        return {"columns": columns, "rows": rows[:limit], "truncated": len(rows) > limit}
    finally:
        connection.close()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("input", type=Path, help="Local SQL file containing one SELECT")
    parser.add_argument("--limit", type=int, default=1000, help="Maximum result rows (1–10000)")
    args = parser.parse_args()
    try:
        with args.input.open("rb") as stream:
            sql = stream.read(MAX_QUERY_BYTES + 1).decode("utf-8")
        result = run_query(sql, args.limit)
        print(json.dumps(result, default=str, allow_nan=False))
    except (OSError, UnicodeError, ValueError, duckdb.Error) as error:
        parser.exit(1, f"query failed: {error}\n")


if __name__ == "__main__":
    main()

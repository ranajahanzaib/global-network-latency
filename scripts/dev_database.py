"""Migrate the local bootstrap registry and record verified snapshot provenance."""

import argparse
import json
import sqlite3
from pathlib import Path

MIGRATIONS = Path(__file__).resolve().parent / "migrations"


def migrate(connection: sqlite3.Connection) -> None:
    version = connection.execute("PRAGMA user_version").fetchone()[0]
    files = sorted(MIGRATIONS.glob("[0-9][0-9][0-9]_*.sql"))
    if version > len(files):
        raise ValueError("local database is newer than this checkout")
    for path in files:
        number = int(path.name[:3])
        if number <= version:
            continue
        if number != version + 1:
            raise ValueError("migration numbers must be consecutive")
        connection.executescript(
            f"BEGIN IMMEDIATE;\n{path.read_text(encoding='utf-8')}\n"
            f"PRAGMA user_version = {number};\nCOMMIT;"
        )
        version = number


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("database", type=Path)
    parser.add_argument("--manifest", type=Path)
    parser.add_argument("--report", type=Path)
    args = parser.parse_args()
    if bool(args.manifest) != bool(args.report):
        parser.error("--manifest and --report must be supplied together")
    args.database.parent.mkdir(parents=True, exist_ok=True)
    with sqlite3.connect(args.database) as connection:
        migrate(connection)
        if args.manifest:
            manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
            if not args.report.is_file():
                raise ValueError("analysis report does not exist")
            with args.report.open(encoding="utf-8") as report:
                json.load(report)
            connection.execute(
                """INSERT OR REPLACE INTO bootstrap_snapshots
                   VALUES (?, ?, ?, ?, ?, ?)""",
                (manifest["sha256"], manifest["source"], manifest["dataset"],
                 manifest["fetched_at_utc"], str(args.manifest), str(args.report)),
            )


if __name__ == "__main__":
    main()

CREATE TABLE bootstrap_snapshots (
    source_sha256 TEXT PRIMARY KEY,
    source TEXT NOT NULL,
    dataset TEXT NOT NULL,
    fetched_at_utc TEXT NOT NULL,
    manifest_path TEXT NOT NULL,
    report_path TEXT NOT NULL
);

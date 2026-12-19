PRAGMA foreign_keys = ON;

CREATE TABLE datasets (
  id TEXT PRIMARY KEY,
  source TEXT NOT NULL,
  attribution TEXT NOT NULL,
  active_snapshot_id TEXT
);

CREATE TABLE processing_runs (
  id TEXT PRIMARY KEY,
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  parameters_json TEXT NOT NULL,
  raw_bytes_reserved INTEGER NOT NULL DEFAULT 0 CHECK (raw_bytes_reserved >= 0),
  status TEXT NOT NULL CHECK (status IN ('queued','processing','published','failed')),
  created_at_utc TEXT NOT NULL,
  updated_at_utc TEXT NOT NULL
);

CREATE TABLE run_stages (
  run_id TEXT NOT NULL REFERENCES processing_runs(id),
  stage TEXT NOT NULL,
  result_json TEXT NOT NULL,
  completed_at_utc TEXT NOT NULL,
  PRIMARY KEY (run_id, stage)
);

CREATE TABLE snapshots (
  id TEXT PRIMARY KEY,
  dataset_id TEXT NOT NULL REFERENCES datasets(id),
  run_id TEXT NOT NULL UNIQUE REFERENCES processing_runs(id),
  manifest_json TEXT NOT NULL,
  published_at_utc TEXT NOT NULL
);

CREATE TABLE incident_summaries (
  snapshot_id TEXT NOT NULL REFERENCES snapshots(id),
  incident_id TEXT NOT NULL,
  summary_json TEXT NOT NULL,
  PRIMARY KEY (snapshot_id, incident_id)
);

CREATE TABLE checkpoints (
  dataset_id TEXT PRIMARY KEY REFERENCES datasets(id),
  snapshot_id TEXT NOT NULL REFERENCES snapshots(id),
  source_version TEXT NOT NULL,
  updated_at_utc TEXT NOT NULL
);

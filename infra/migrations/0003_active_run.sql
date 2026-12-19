CREATE UNIQUE INDEX one_active_run_per_dataset ON processing_runs(dataset_id)
 WHERE status IN ('queued', 'processing');

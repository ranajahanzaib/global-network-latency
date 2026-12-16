SELECT count(*) AS rows
FROM read_csv_auto('/data/normalized/geocables-latency-daily-*.csv');

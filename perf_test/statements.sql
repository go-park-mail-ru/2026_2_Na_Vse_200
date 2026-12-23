SELECT queryid, calls, rows, round(total_exec_time::numeric, 3) AS total_ms,
       round(mean_exec_time::numeric, 3) AS mean_ms,
       shared_blks_hit, shared_blks_read, temp_blks_read, temp_blks_written, query
FROM db_metrics.pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
  AND (query LIKE '%FROM playlist p WHERE p.owner_id%' OR query LIKE '%INSERT INTO playlist AS p%')
ORDER BY total_exec_time DESC;

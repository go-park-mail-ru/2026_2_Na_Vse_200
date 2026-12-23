SELECT id AS owner_id FROM account
WHERE email = 'perf-' || :'run_id' || '-0000@example.invalid' \gset

SELECT current_database(), version();
SELECT indexname, indexdef FROM pg_indexes
WHERE schemaname = 'public' AND tablename IN ('playlist', 'playlist_item') ORDER BY indexname;
SELECT relname, pg_total_relation_size(relid) AS total_bytes, n_live_tup
FROM pg_stat_user_tables WHERE relname IN ('playlist', 'playlist_item', 'track', 'account') ORDER BY relname;

SET ROLE music_api;
EXPLAIN (ANALYZE, BUFFERS)
SELECT p.id::text, p.title, p.description, p.cover_file_id::text, (
    SELECT count(*) FROM playlist_item pi JOIN track t ON t.id = pi.track_id
    WHERE pi.playlist_id = p.id AND t.status = 'published'
)
FROM playlist p WHERE p.owner_id = :'owner_id'::uuid ORDER BY p.created_at DESC, p.id;
RESET ROLE;

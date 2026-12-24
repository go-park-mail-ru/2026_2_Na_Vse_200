WITH expected AS (
    SELECT 'perf-' || :'run_id' || '-' || lpad(i::text, 6, '0') AS title,
           'perf-' || :'run_id' || '-' || lpad((i % :owners)::text, 4, '0') || '@example.invalid' AS email
    FROM generate_series(0, :owners * :per_owner - 1) i
), actual AS (
    SELECT a.email, p.title
    FROM playlist p JOIN account a ON a.id = p.owner_id
    WHERE a.email LIKE 'perf-' || :'run_id' || '-%@example.invalid'
), matched AS (
    SELECT DISTINCT e.title FROM expected e JOIN actual a USING (email, title)
), distribution AS (
    SELECT email, count(*) AS amount FROM actual GROUP BY email
)
SELECT json_build_object(
    'expected', :owners * :per_owner,
    'actual', (SELECT count(*) FROM actual),
    'matched', (SELECT count(*) FROM matched),
    'distinct_titles', (SELECT count(DISTINCT title) FROM actual),
    'owners_with_playlists', (SELECT count(*) FROM distribution),
    'min_per_owner', (SELECT min(amount) FROM distribution),
    'max_per_owner', (SELECT max(amount) FROM distribution),
    'total_playlist_rows', (SELECT count(*) FROM playlist)
);

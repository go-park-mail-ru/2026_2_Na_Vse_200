WITH expected AS (
    SELECT i AS index,
           'perf-' || :'run_id' || '-' || lpad(i::text, 6, '0') AS title,
           'perf-' || :'run_id' || '-' || lpad((i % :owners)::text, 4, '0') || '@example.invalid' AS email
    FROM generate_series(0, :owners * :per_owner - 1) i
), actual AS (
    SELECT a.email, p.title FROM playlist p JOIN account a ON a.id = p.owner_id
    WHERE a.email LIKE 'perf-' || :'run_id' || '-%@example.invalid'
)
SELECT COALESCE(json_agg(e.index ORDER BY e.index), '[]'::json)
FROM expected e LEFT JOIN actual a USING (email, title)
WHERE a.title IS NULL;

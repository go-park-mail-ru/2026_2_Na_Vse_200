DO $$
BEGIN
    IF session_user <> 'music_api' OR current_user <> 'music_api' THEN
        RAISE EXCEPTION 'connect as music_api';
    END IF;
    IF current_setting('auto_explain.log_min_duration', true) IS DISTINCT FROM '500ms' THEN
        RAISE EXCEPTION 'auto_explain must be loaded at login with a 500ms threshold';
    END IF;
END;
$$;

SELECT session_user, current_user;
SHOW auto_explain.log_min_duration;
SELECT pg_sleep(0.65) AS dz3_slow_check;

\set ON_ERROR_STOP off
SELECT 1 / 0;
\if :ERROR
    SELECT :'SQLSTATE' = '22012' AS expected_error \gset
\else
    \set expected_error false
\endif
\set ON_ERROR_STOP on
\if :expected_error
    \echo SQLSTATE 22012 recorded
\else
    DO $$ BEGIN RAISE EXCEPTION 'expected division_by_zero (22012)'; END $$;
\endif

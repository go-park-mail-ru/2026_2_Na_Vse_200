DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'music_api') THEN
        REVOKE SELECT, INSERT ON listening_event FROM music_api;
        REVOKE UPDATE (listened_ms) ON listening_event FROM music_api;
        GRANT SELECT (account_id), DELETE ON listening_event TO music_api;
    END IF;
END
$$;

DROP INDEX listening_event_account_started_at;
ALTER TABLE listening_event DROP COLUMN listened_ms;

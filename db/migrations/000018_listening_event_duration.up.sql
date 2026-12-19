ALTER TABLE listening_event
    ADD COLUMN listened_ms bigint NOT NULL DEFAULT 0 CHECK (listened_ms >= 0);

CREATE INDEX listening_event_account_started_at ON listening_event (account_id, started_at);

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'music_api') THEN
        GRANT SELECT, INSERT ON listening_event TO music_api;
        GRANT UPDATE (listened_ms) ON listening_event TO music_api;
    END IF;
END
$$;

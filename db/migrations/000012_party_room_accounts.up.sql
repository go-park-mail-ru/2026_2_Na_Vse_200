CREATE TABLE music_room_member (
    room_id uuid NOT NULL REFERENCES music_room (id) ON DELETE CASCADE,
    account_id uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    submitted_at timestamptz,
    PRIMARY KEY (room_id, account_id)
);

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'music_api') THEN
        GRANT SELECT, INSERT, UPDATE ON music_room_member TO music_api;
    END IF;
END
$$;

ALTER TABLE music_room_queue
    ADD COLUMN added_by_account_id uuid REFERENCES account (id) ON DELETE SET NULL;

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'music_api') THEN
        GRANT DELETE ON music_room_member TO music_api;
    END IF;
END
$$;

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'music_api') THEN
        REVOKE DELETE ON music_room_member FROM music_api;
    END IF;
END
$$;

ALTER TABLE music_room_queue DROP COLUMN added_by_account_id;

CREATE FUNCTION notify_music_room_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    PERFORM pg_notify('music_room_change', NEW.id::text);
    RETURN NULL;
END;
$$;

CREATE TRIGGER music_room_changed
AFTER UPDATE ON music_room
FOR EACH ROW
WHEN (
    OLD.revision IS DISTINCT FROM NEW.revision
    OR OLD.closed_at IS DISTINCT FROM NEW.closed_at
    OR OLD.lease_until IS DISTINCT FROM NEW.lease_until
)
EXECUTE FUNCTION notify_music_room_change();

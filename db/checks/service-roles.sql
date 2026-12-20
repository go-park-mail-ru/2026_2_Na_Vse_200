\set ON_ERROR_STOP on

BEGIN;

WITH fixture AS (
    INSERT INTO public.account (email, password_hash, display_name)
    VALUES (gen_random_uuid() || '@example.invalid', 'fixture-hash', 'Service role check')
    RETURNING id
)
SELECT set_config('music_check.account_id', id::text, true) FROM fixture;

WITH audio AS (
    INSERT INTO public.media_file (storage_key, mime_type, byte_size, duration_ms)
    VALUES ('checks/listening-' || current_setting('music_check.account_id') || '.mp3', 'audio/mpeg', 1, 180000)
    RETURNING id
), fixture_track AS (
    INSERT INTO public.track (uploader_id, title, audio_file_id, status)
    SELECT current_setting('music_check.account_id')::uuid, 'Listening check', id, 'published' FROM audio
    RETURNING id
)
SELECT set_config('music_check.track_id', id::text, true) FROM fixture_track;

SET LOCAL ROLE music_auth;
DO $$
DECLARE
    owner_id uuid := current_setting('music_check.account_id')::uuid;
    new_session uuid := gen_random_uuid();
BEGIN
    INSERT INTO public.auth_session (id, account_id, expires_at, credential_version)
    SELECT new_session, id, now() + interval '1 hour', credential_version
    FROM public.account WHERE id = owner_id FOR SHARE;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'Auth did not create a session';
    END IF;
    IF NOT EXISTS (
        SELECT FROM public.auth_session s
        JOIN public.account a ON a.id = s.account_id
        WHERE s.id = new_session AND s.credential_version = a.credential_version
    ) THEN
        RAISE EXCEPTION 'Auth could not verify the session';
    END IF;
    IF has_column_privilege('public.account', 'password_hash', 'SELECT')
       OR has_column_privilege('public.account', 'credential_version', 'UPDATE')
       OR has_table_privilege('public.playlist', 'SELECT,INSERT,UPDATE,DELETE') THEN
        RAISE EXCEPTION 'music_auth has extra privileges';
    END IF;
    RAISE NOTICE 'music_auth: session created and verified';
END;
$$;
RESET ROLE;

SET LOCAL ROLE music_users;
DO $$
DECLARE
    owner_id uuid := current_setting('music_check.account_id')::uuid;
    avatar_id uuid;
    saved_name text;
BEGIN
    INSERT INTO public.media_file (storage_key, mime_type, byte_size, duration_ms)
    VALUES ('checks/' || owner_id || '.png', 'image/png', 1, NULL)
    RETURNING id INTO avatar_id;
    UPDATE public.account SET avatar_file_id = avatar_id, display_name = 'Updated'
    WHERE id = owner_id RETURNING display_name INTO saved_name;
    IF saved_name IS DISTINCT FROM 'Updated' THEN
        RAISE EXCEPTION 'Users did not update the profile';
    END IF;
    IF has_column_privilege('public.account', 'password_hash', 'SELECT,UPDATE')
       OR has_column_privilege('public.account', 'credential_version', 'SELECT,UPDATE')
       OR has_column_privilege('public.account', 'email', 'UPDATE')
       OR has_table_privilege('public.auth_session', 'SELECT,INSERT,UPDATE,DELETE')
       OR has_table_privilege('public.playlist', 'UPDATE,DELETE') THEN
        RAISE EXCEPTION 'music_users has extra privileges';
    END IF;
    RAISE NOTICE 'music_users: profile and avatar updated';
END;
$$;
RESET ROLE;

SET LOCAL ROLE music_artist;
DO $$
BEGIN
    PERFORM a.id, t.title, m.duration_ms
    FROM public.artist a
    JOIN public.track_artist ta ON ta.artist_id = a.id
    JOIN public.track t ON t.id = ta.track_id
    JOIN public.media_file m ON m.id = t.audio_file_id
    LIMIT 1;
    PERFORM a.id
    FROM public.album a JOIN public.album_artist aa ON aa.album_id = a.id LIMIT 1;
    IF has_table_privilege('public.account', 'SELECT,INSERT,UPDATE,DELETE')
       OR has_table_privilege('public.playlist', 'SELECT,INSERT,UPDATE,DELETE')
       OR has_table_privilege('public.track', 'INSERT,UPDATE,DELETE')
       OR has_column_privilege('public.media_file', 'storage_key', 'SELECT')
       OR has_column_privilege('public.media_file', 'updated_at', 'UPDATE') THEN
        RAISE EXCEPTION 'music_artist has extra privileges';
    END IF;
    RAISE NOTICE 'music_artist: catalog read, unrelated data inaccessible';
END;
$$;
RESET ROLE;

SET LOCAL ROLE music_api;
DO $$
DECLARE
    event_id uuid := gen_random_uuid();
    owner_id uuid := current_setting('music_check.account_id')::uuid;
    fixture_track_id uuid := current_setting('music_check.track_id')::uuid;
    duration bigint;
BEGIN
    INSERT INTO public.listening_event (id, account_id, track_id, started_at, listened_ms)
    VALUES (event_id, owner_id, fixture_track_id, now(), 30000);
    UPDATE public.listening_event SET listened_ms = 45000 WHERE id = event_id;
    SELECT listened_ms INTO duration FROM public.listening_event WHERE id = event_id AND account_id = owner_id;
    IF duration IS DISTINCT FROM 45000 THEN
        RAISE EXCEPTION 'music_api failed to store listening duration';
    END IF;
    IF has_column_privilege('public.listening_event', 'account_id', 'UPDATE')
       OR has_column_privilege('public.listening_event', 'track_id', 'UPDATE')
       OR has_table_privilege('music_auth', 'public.listening_event', 'SELECT,INSERT,UPDATE,DELETE')
       OR has_table_privilege('music_users', 'public.listening_event', 'SELECT,INSERT,UPDATE,DELETE')
       OR has_table_privilege('music_artist', 'public.listening_event', 'SELECT,INSERT,UPDATE,DELETE') THEN
        RAISE EXCEPTION 'unexpected listening event privileges';
    END IF;
    DELETE FROM public.listening_event WHERE id = event_id;
    RAISE NOTICE 'music_api: listening event created, updated, read and deleted';
END;
$$;
RESET ROLE;
DELETE FROM public.track WHERE id = current_setting('music_check.track_id')::uuid;

SET LOCAL ROLE music_api;
DELETE FROM public.account WHERE id = current_setting('music_check.account_id')::uuid;
RESET ROLE;
DO $$
BEGIN
    IF EXISTS (
        SELECT FROM public.auth_session WHERE account_id = current_setting('music_check.account_id')::uuid
    ) THEN
        RAISE EXCEPTION 'account deletion did not clear the session';
    END IF;
END;
$$;

ROLLBACK;

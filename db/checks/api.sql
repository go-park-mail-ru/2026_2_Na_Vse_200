BEGIN;

DO $$
DECLARE
    user_id uuid;
    cover_id uuid;
    check_playlist_id uuid;
    probe_id uuid := gen_random_uuid();
BEGIN
    IF current_user <> 'music_api' OR session_user <> 'music_api' THEN
        RAISE EXCEPTION 'connect as music_api';
    END IF;

    INSERT INTO public.account (email, password_hash, display_name)
    VALUES (probe_id || '@example.invalid', 'fixture-hash', 'DB check')
    RETURNING id INTO user_id;

    INSERT INTO public.media_file (storage_key, mime_type, byte_size)
    VALUES ('checks/' || probe_id || '.png', 'image/png', 1)
    RETURNING id INTO cover_id;

    UPDATE public.account SET credential_version = credential_version + 1 WHERE id = user_id;

    INSERT INTO public.playlist (owner_id, title, cover_file_id) VALUES (user_id, 'DB check playlist', cover_id)
    RETURNING id INTO check_playlist_id;
    INSERT INTO public.playlist_import (owner_id, legacy_id) VALUES (user_id, probe_id::text);
    UPDATE public.playlist_import SET playlist_id = check_playlist_id, skipped_track_ids = '{}'
    WHERE owner_id = user_id AND legacy_id = probe_id::text;
    UPDATE public.playlist SET revision = revision + 1 WHERE id = check_playlist_id;
    DELETE FROM public.playlist WHERE id = check_playlist_id;

    PERFORM 1 FROM public.track WHERE status = 'published' LIMIT 1;
    UPDATE public.track SET uploader_id = '10000000-0000-4000-8000-000000000001'
    WHERE uploader_id = user_id;
    DELETE FROM public.listening_event WHERE account_id = user_id;
    DELETE FROM public.account WHERE id = user_id;
    DELETE FROM public.media_file WHERE id = cover_id;

    IF has_table_privilege('public.account', 'TRUNCATE')
       OR has_table_privilege('public.auth_session', 'SELECT,INSERT,DELETE')
       OR has_column_privilege('public.account', 'display_name', 'UPDATE')
       OR has_column_privilege('public.account', 'avatar_file_id', 'UPDATE')
       OR has_column_privilege('public.track', 'title', 'UPDATE')
       OR has_column_privilege('public.media_file', 'mime_type', 'UPDATE')
       OR pg_has_role('music_owner', 'SET') THEN
        RAISE EXCEPTION 'music_api has extra privileges';
    END IF;

    BEGIN
        CREATE TABLE public.admin_probe (id int);
        RAISE EXCEPTION 'music_api can create tables';
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'CREATE TABLE denied (%)', SQLSTATE;
    END;

    BEGIN
        PERFORM version FROM public.schema_migrations;
        RAISE EXCEPTION 'music_api can read schema_migrations';
    EXCEPTION WHEN insufficient_privilege THEN
        RAISE NOTICE 'schema_migrations read denied (%)', SQLSTATE;
    END;

    BEGIN
        INSERT INTO public.account (email, password_hash, display_name)
        VALUES ('', 'fixture-hash', 'DB check');
        RAISE EXCEPTION 'account email constraint was not enforced';
    EXCEPTION WHEN check_violation THEN
        RAISE NOTICE 'invalid email rejected (%)', SQLSTATE;
    END;
END;
$$;

ROLLBACK;

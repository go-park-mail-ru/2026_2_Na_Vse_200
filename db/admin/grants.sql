\set ON_ERROR_STOP on

BEGIN;
SET LOCAL lock_timeout = '5s';
SET LOCAL ROLE music_owner;

REVOKE ALL ON TABLE public.account, public.auth_session, public.media_file, public.artist,
    public.album, public.track, public.track_artist, public.album_artist, public.album_track,
    public.playlist, public.playlist_item, public.playlist_import, public.playlist_share, public.favorite_track, public.chart, public.chart_item,
    public.listening_event, public.schema_migrations
    FROM PUBLIC, music_api, music_auth, music_users, music_artist, music_monitor;

-- Табличный REVOKE оставляет отдельно выданные права на столбцы.
REVOKE UPDATE (display_name, avatar_file_id) ON TABLE public.account FROM music_api;

REVOKE ALL ON FUNCTION public.set_updated_at(), public.validate_media_role(),
    public.preserve_media_category() FROM PUBLIC, music_api, music_auth, music_users, music_artist, music_monitor;

GRANT SELECT ON TABLE public.account, public.media_file, public.artist,
    public.album, public.track, public.track_artist, public.album_artist, public.album_track,
    public.favorite_track, public.playlist, public.playlist_item, public.playlist_import TO music_api;
GRANT INSERT, DELETE ON TABLE public.account, public.favorite_track TO music_api;
GRANT INSERT, DELETE ON TABLE public.media_file, public.playlist, public.playlist_item TO music_api;
GRANT SELECT, INSERT, DELETE ON TABLE public.playlist_share TO music_api;
GRANT INSERT ON TABLE public.playlist_import TO music_api;
GRANT UPDATE (email, password_hash, credential_version) ON TABLE public.account TO music_api;
GRANT UPDATE (title, description, cover_file_id, revision) ON TABLE public.playlist TO music_api;
GRANT UPDATE (playlist_id, skipped_track_ids) ON TABLE public.playlist_import TO music_api;

-- validate_media_role() использует FOR KEY SHARE и требует UPDATE хотя бы одного столбца.
GRANT UPDATE (updated_at) ON TABLE public.media_file TO music_api;

-- При удалении аккаунта треки переходят служебному аккаунту, история удаляется.
GRANT UPDATE (uploader_id) ON TABLE public.track TO music_api;
GRANT SELECT, INSERT, DELETE ON TABLE public.listening_event TO music_api;
GRANT UPDATE (listened_ms) ON TABLE public.listening_event TO music_api;

GRANT SELECT, INSERT, DELETE ON TABLE public.auth_session TO music_auth;
GRANT SELECT (id, credential_version) ON TABLE public.account TO music_auth;
-- FOR SHARE при выдаче сессии требует UPDATE хотя бы одного столбца аккаунта.
GRANT UPDATE (updated_at) ON TABLE public.account TO music_auth;

GRANT SELECT (id, email, display_name, avatar_file_id, created_at) ON TABLE public.account TO music_users;
GRANT UPDATE (display_name, avatar_file_id) ON TABLE public.account TO music_users;
GRANT SELECT (id, mime_type, created_at, updated_at) ON TABLE public.media_file TO music_users;
GRANT INSERT (storage_key, mime_type, byte_size, duration_ms) ON TABLE public.media_file TO music_users;
GRANT UPDATE (updated_at) ON TABLE public.media_file TO music_users;

GRANT SELECT ON TABLE public.artist, public.album, public.track,
    public.track_artist, public.album_artist TO music_artist;
GRANT SELECT (id, duration_ms) ON TABLE public.media_file TO music_artist;

DO $$
BEGIN
    IF to_regclass('public.music_room') IS NOT NULL THEN
        REVOKE ALL ON TABLE public.music_room, public.music_room_guest, public.music_room_queue
            FROM PUBLIC, music_api, music_auth, music_users, music_artist, music_monitor;
        GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE public.music_room TO music_api;
        GRANT SELECT, INSERT, UPDATE ON TABLE public.music_room_guest, public.music_room_queue TO music_api;
    END IF;
    IF to_regclass('public.music_room_member') IS NOT NULL THEN
        REVOKE ALL ON TABLE public.music_room_member
            FROM PUBLIC, music_api, music_auth, music_users, music_artist, music_monitor;
        GRANT SELECT, INSERT, UPDATE ON TABLE public.music_room_member TO music_api;
        IF EXISTS (
            SELECT FROM information_schema.columns
            WHERE table_schema = 'public' AND table_name = 'music_room_queue' AND column_name = 'added_by_account_id'
        ) THEN
            GRANT DELETE ON TABLE public.music_room_member TO music_api;
        END IF;
    END IF;
END
$$;

DO $$
BEGIN
    IF to_regclass('public.email_token') IS NOT NULL THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON public.email_token TO music_api;
        GRANT UPDATE (email_verified_at) ON public.account TO music_api;
    END IF;
END $$;
COMMIT;

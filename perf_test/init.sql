--
-- PostgreSQL database dump
--

\restrict KeGCFLQXEm9rUqgDdIrgrb5KdnUFqCMzRMpemb9ndRMmf9Cw85rhZoZigwXO7wy

-- Dumped from database version 18.6
-- Dumped by pg_dump version 18.6

SET statement_timeout = 0;
SET lock_timeout = 0;
SET idle_in_transaction_session_timeout = 0;
SET transaction_timeout = 0;
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
SELECT pg_catalog.set_config('search_path', '', false);
SET check_function_bodies = false;
SET xmloption = content;
SET client_min_messages = warning;
SET row_security = off;

--
-- Name: db_metrics; Type: SCHEMA; Schema: -; Owner: -
--

CREATE SCHEMA db_metrics;


--
-- Name: public; Type: SCHEMA; Schema: -; Owner: -
--

-- *not* creating schema, since initdb creates it


--
-- Name: pg_stat_statements; Type: EXTENSION; Schema: -; Owner: -
--

CREATE EXTENSION IF NOT EXISTS pg_stat_statements WITH SCHEMA db_metrics;


--
-- Name: EXTENSION pg_stat_statements; Type: COMMENT; Schema: -; Owner: -
--

COMMENT ON EXTENSION pg_stat_statements IS 'track planning and execution statistics of all SQL statements executed';


--
-- Name: notify_music_room_change(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.notify_music_room_change() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    PERFORM pg_notify('music_room_change', NEW.id::text);
    RETURN NULL;
END;
$$;


--
-- Name: preserve_media_category(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.preserve_media_category() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    IF split_part(NEW.mime_type, '/', 1) IS DISTINCT FROM split_part(OLD.mime_type, '/', 1) THEN
        RAISE EXCEPTION 'Cannot change media file category from % to %', OLD.mime_type, NEW.mime_type
            USING ERRCODE = '23514', TABLE = TG_TABLE_NAME, COLUMN = 'mime_type';
    END IF;
    RETURN NEW;
END;
$$;


--
-- Name: set_updated_at(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.set_updated_at() RETURNS trigger
    LANGUAGE plpgsql
    AS $$
BEGIN
    NEW.updated_at := clock_timestamp();
    RETURN NEW;
END;
$$;


--
-- Name: validate_media_role(); Type: FUNCTION; Schema: public; Owner: -
--

CREATE FUNCTION public.validate_media_role() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path TO 'public'
    AS $$
DECLARE
    file_id uuid;
    file_mime text;
BEGIN
    file_id := (to_jsonb(NEW) ->> TG_ARGV[0])::uuid;
    IF file_id IS NULL THEN
        RETURN NEW;
    END IF;

    SELECT mime_type INTO file_mime
    FROM media_file
    WHERE id = file_id
    FOR KEY SHARE;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'Media file % does not exist', file_id
            USING ERRCODE = '23503', TABLE = TG_TABLE_NAME, COLUMN = TG_ARGV[0];
    END IF;
    IF file_mime NOT LIKE (TG_ARGV[1] || '/%') THEN
        RAISE EXCEPTION 'Media file % must have category %, got %', file_id, TG_ARGV[1], file_mime
            USING ERRCODE = '23514', TABLE = TG_TABLE_NAME, COLUMN = TG_ARGV[0];
    END IF;
    RETURN NEW;
END;
$$;


SET default_tablespace = '';

SET default_table_access_method = heap;

--
-- Name: account; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.account (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    email text NOT NULL,
    password_hash text NOT NULL,
    display_name text NOT NULL,
    avatar_file_id uuid,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    system_key text,
    credential_version bigint DEFAULT 1 NOT NULL,
    CONSTRAINT account_display_name_check CHECK ((btrim(display_name) <> ''::text)),
    CONSTRAINT account_email_check CHECK (((email <> ''::text) AND (email = lower(btrim(email))))),
    CONSTRAINT account_password_hash_check CHECK ((btrim(password_hash) <> ''::text)),
    CONSTRAINT account_timestamps_check CHECK ((updated_at >= created_at))
);


--
-- Name: COLUMN account.system_key; Type: COMMENT; Schema: public; Owner: -
--

COMMENT ON COLUMN public.account.system_key IS 'Устойчивое назначение служебного аккаунта, независимое от UUID';


--
-- Name: album; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.album (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    title text NOT NULL,
    release_date date,
    cover_file_id uuid,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT album_timestamps_check CHECK ((updated_at >= created_at)),
    CONSTRAINT album_title_check CHECK ((btrim(title) <> ''::text))
);


--
-- Name: album_artist; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.album_artist (
    album_id uuid NOT NULL,
    artist_id uuid NOT NULL
);


--
-- Name: album_track; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.album_track (
    album_id uuid NOT NULL,
    track_id uuid NOT NULL,
    track_number integer NOT NULL,
    CONSTRAINT album_track_number_check CHECK ((track_number > 0))
);


--
-- Name: artist; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.artist (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name text NOT NULL,
    biography text DEFAULT ''::text NOT NULL,
    image_file_id uuid,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT artist_name_check CHECK ((btrim(name) <> ''::text)),
    CONSTRAINT artist_timestamps_check CHECK ((updated_at >= created_at))
);


--
-- Name: auth_session; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.auth_session (
    id uuid NOT NULL,
    account_id uuid NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    credential_version bigint NOT NULL,
    CONSTRAINT auth_session_created_at_check CHECK (isfinite(created_at)),
    CONSTRAINT auth_session_expires_at_check CHECK (isfinite(expires_at))
);


--
-- Name: chart; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.chart (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    name text NOT NULL,
    period_start timestamp with time zone NOT NULL,
    period_end timestamp with time zone NOT NULL,
    cover_file_id uuid,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT chart_name_check CHECK ((btrim(name) <> ''::text)),
    CONSTRAINT chart_period_check CHECK ((period_end > period_start)),
    CONSTRAINT chart_timestamps_check CHECK ((updated_at >= created_at))
);


--
-- Name: chart_item; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.chart_item (
    chart_id uuid NOT NULL,
    track_id uuid NOT NULL,
    "position" integer NOT NULL,
    streams_count bigint NOT NULL,
    CONSTRAINT chart_item_position_check CHECK (("position" > 0)),
    CONSTRAINT chart_item_streams_count_check CHECK ((streams_count >= 0))
);


--
-- Name: favorite_track; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.favorite_track (
    account_id uuid NOT NULL,
    track_id uuid NOT NULL
);


--
-- Name: listening_event; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.listening_event (
    id uuid NOT NULL,
    account_id uuid NOT NULL,
    track_id uuid NOT NULL,
    started_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    listened_ms bigint DEFAULT 0 NOT NULL,
    CONSTRAINT listening_event_listened_ms_check CHECK ((listened_ms >= 0))
);


--
-- Name: media_file; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.media_file (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    mime_type text NOT NULL,
    byte_size bigint NOT NULL,
    duration_ms bigint,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    storage_key text NOT NULL,
    CONSTRAINT media_file_byte_size_check CHECK ((byte_size > 0)),
    CONSTRAINT media_file_storage_key_check CHECK (((btrim(storage_key) <> ''::text) AND (storage_key !~ '(^/|/$|//)'::text) AND (strpos(storage_key, chr(92)) = 0) AND (strpos(storage_key, ':'::text) = 0) AND (storage_key !~ '(^|/)[.]{1,2}(/|$)'::text) AND (storage_key !~ '[[:cntrl:]]'::text))),
    CONSTRAINT media_file_timestamps_check CHECK ((updated_at >= created_at)),
    CONSTRAINT media_file_type_duration_check CHECK ((((mime_type ~~ 'audio/%'::text) AND (duration_ms IS NOT NULL) AND (duration_ms > 0)) OR ((mime_type ~~ 'image/%'::text) AND (duration_ms IS NULL))))
);


--
-- Name: music_room; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.music_room (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    invite uuid DEFAULT gen_random_uuid() NOT NULL,
    title text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    expires_at timestamp with time zone DEFAULT (now() + '12:00:00'::interval) NOT NULL,
    closed_at timestamp with time zone,
    revision bigint DEFAULT 1 NOT NULL,
    lease_id uuid,
    lease_until timestamp with time zone,
    playing boolean DEFAULT false NOT NULL,
    playback_position_ms bigint DEFAULT 0 NOT NULL,
    playback_updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT music_room_playback_position_ms_check CHECK ((playback_position_ms >= 0)),
    CONSTRAINT music_room_title_check CHECK (((char_length(title) >= 1) AND (char_length(title) <= 60)))
);


--
-- Name: music_room_guest; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.music_room_guest (
    room_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    name text NOT NULL,
    submitted_at timestamp with time zone,
    CONSTRAINT music_room_guest_name_check CHECK (((char_length(name) >= 1) AND (char_length(name) <= 32)))
);


--
-- Name: music_room_member; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.music_room_member (
    room_id uuid NOT NULL,
    account_id uuid NOT NULL,
    submitted_at timestamp with time zone,
    joined_at timestamp with time zone DEFAULT clock_timestamp() NOT NULL
);


--
-- Name: music_room_queue; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.music_room_queue (
    room_id uuid NOT NULL,
    id uuid NOT NULL,
    track_id uuid NOT NULL,
    added_by text NOT NULL,
    "position" bigint NOT NULL,
    state text DEFAULT 'queued'::text NOT NULL,
    added_by_account_id uuid,
    CONSTRAINT music_room_queue_added_by_check CHECK (((char_length(added_by) >= 1) AND (char_length(added_by) <= 32))),
    CONSTRAINT music_room_queue_state_check CHECK ((state = ANY (ARRAY['queued'::text, 'current'::text, 'played'::text, 'removed'::text])))
);


--
-- Name: playlist; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.playlist (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    owner_id uuid NOT NULL,
    title text NOT NULL,
    description text DEFAULT ''::text NOT NULL,
    cover_file_id uuid,
    is_public boolean DEFAULT false NOT NULL,
    revision bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT playlist_revision_check CHECK ((revision >= 0)),
    CONSTRAINT playlist_timestamps_check CHECK ((updated_at >= created_at)),
    CONSTRAINT playlist_title_check CHECK ((btrim(title) <> ''::text))
);


--
-- Name: playlist_import; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.playlist_import (
    owner_id uuid NOT NULL,
    legacy_id text NOT NULL,
    playlist_id uuid,
    skipped_track_ids text[] DEFAULT '{}'::text[] NOT NULL
);


--
-- Name: playlist_item; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.playlist_item (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    playlist_id uuid NOT NULL,
    track_id uuid NOT NULL,
    "position" integer NOT NULL,
    CONSTRAINT playlist_item_position_check CHECK (("position" > 0))
);


--
-- Name: playlist_share; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.playlist_share (
    playlist_id uuid NOT NULL,
    token text NOT NULL,
    CONSTRAINT playlist_share_token_check CHECK ((token ~ '^[A-Za-z0-9_-]{43}$'::text))
);


--
-- Name: schema_migrations; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.schema_migrations (
    version bigint NOT NULL,
    dirty boolean NOT NULL
);


--
-- Name: track; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.track (
    id uuid DEFAULT gen_random_uuid() NOT NULL,
    uploader_id uuid NOT NULL,
    title text NOT NULL,
    audio_file_id uuid NOT NULL,
    cover_file_id uuid,
    status text DEFAULT 'draft'::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    CONSTRAINT track_status_check CHECK ((status = ANY (ARRAY['draft'::text, 'published'::text, 'unpublished'::text]))),
    CONSTRAINT track_timestamps_check CHECK ((updated_at >= created_at)),
    CONSTRAINT track_title_check CHECK ((btrim(title) <> ''::text))
);


--
-- Name: track_artist; Type: TABLE; Schema: public; Owner: -
--

CREATE TABLE public.track_artist (
    track_id uuid NOT NULL,
    artist_id uuid NOT NULL
);


--
-- Name: account account_email_uk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.account
    ADD CONSTRAINT account_email_uk UNIQUE (email);


--
-- Name: account account_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.account
    ADD CONSTRAINT account_pk PRIMARY KEY (id);


--
-- Name: account account_system_key_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.account
    ADD CONSTRAINT account_system_key_key UNIQUE (system_key);


--
-- Name: album_artist album_artist_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album_artist
    ADD CONSTRAINT album_artist_pk PRIMARY KEY (album_id, artist_id);


--
-- Name: album album_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album
    ADD CONSTRAINT album_pk PRIMARY KEY (id);


--
-- Name: album_track album_track_number_uk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album_track
    ADD CONSTRAINT album_track_number_uk UNIQUE (album_id, track_number) DEFERRABLE;


--
-- Name: album_track album_track_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album_track
    ADD CONSTRAINT album_track_pk PRIMARY KEY (album_id, track_id);


--
-- Name: artist artist_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artist
    ADD CONSTRAINT artist_pk PRIMARY KEY (id);


--
-- Name: auth_session auth_session_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.auth_session
    ADD CONSTRAINT auth_session_pk PRIMARY KEY (id);


--
-- Name: chart_item chart_item_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chart_item
    ADD CONSTRAINT chart_item_pk PRIMARY KEY (chart_id, track_id);


--
-- Name: chart_item chart_item_position_uk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chart_item
    ADD CONSTRAINT chart_item_position_uk UNIQUE (chart_id, "position") DEFERRABLE;


--
-- Name: chart chart_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chart
    ADD CONSTRAINT chart_pk PRIMARY KEY (id);


--
-- Name: favorite_track favorite_track_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.favorite_track
    ADD CONSTRAINT favorite_track_pk PRIMARY KEY (account_id, track_id);


--
-- Name: listening_event listening_event_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.listening_event
    ADD CONSTRAINT listening_event_pk PRIMARY KEY (id);


--
-- Name: media_file media_file_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.media_file
    ADD CONSTRAINT media_file_pk PRIMARY KEY (id);


--
-- Name: media_file media_file_storage_key_uk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.media_file
    ADD CONSTRAINT media_file_storage_key_uk UNIQUE (storage_key);


--
-- Name: music_room_guest music_room_guest_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_guest
    ADD CONSTRAINT music_room_guest_pkey PRIMARY KEY (room_id, token_hash);


--
-- Name: music_room_member music_room_member_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_member
    ADD CONSTRAINT music_room_member_pkey PRIMARY KEY (room_id, account_id);


--
-- Name: music_room music_room_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room
    ADD CONSTRAINT music_room_pkey PRIMARY KEY (id);


--
-- Name: music_room_queue music_room_queue_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_queue
    ADD CONSTRAINT music_room_queue_pkey PRIMARY KEY (room_id, id);


--
-- Name: playlist_import playlist_import_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_import
    ADD CONSTRAINT playlist_import_pkey PRIMARY KEY (owner_id, legacy_id);


--
-- Name: playlist_import playlist_import_playlist_id_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_import
    ADD CONSTRAINT playlist_import_playlist_id_key UNIQUE (playlist_id);


--
-- Name: playlist_item playlist_item_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_item
    ADD CONSTRAINT playlist_item_pk PRIMARY KEY (id);


--
-- Name: playlist_item playlist_item_position_uk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_item
    ADD CONSTRAINT playlist_item_position_uk UNIQUE (playlist_id, "position") DEFERRABLE;


--
-- Name: playlist_item playlist_item_track_uk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_item
    ADD CONSTRAINT playlist_item_track_uk UNIQUE (playlist_id, track_id);


--
-- Name: playlist playlist_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist
    ADD CONSTRAINT playlist_pk PRIMARY KEY (id);


--
-- Name: playlist_share playlist_share_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_share
    ADD CONSTRAINT playlist_share_pkey PRIMARY KEY (playlist_id);


--
-- Name: playlist_share playlist_share_token_key; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_share
    ADD CONSTRAINT playlist_share_token_key UNIQUE (token);


--
-- Name: schema_migrations schema_migrations_pkey; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.schema_migrations
    ADD CONSTRAINT schema_migrations_pkey PRIMARY KEY (version);


--
-- Name: track_artist track_artist_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.track_artist
    ADD CONSTRAINT track_artist_pk PRIMARY KEY (track_id, artist_id);


--
-- Name: track track_pk; Type: CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.track
    ADD CONSTRAINT track_pk PRIMARY KEY (id);


--
-- Name: listening_event_account_started_at; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX listening_event_account_started_at ON public.listening_event USING btree (account_id, started_at);


--
-- Name: music_room_expiry; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX music_room_expiry ON public.music_room USING btree (expires_at);


--
-- Name: music_room_member_account_joined; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX music_room_member_account_joined ON public.music_room_member USING btree (account_id, joined_at DESC);


--
-- Name: music_room_open_owner; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX music_room_open_owner ON public.music_room USING btree (owner_id) WHERE (closed_at IS NULL);


--
-- Name: music_room_queue_current; Type: INDEX; Schema: public; Owner: -
--

CREATE UNIQUE INDEX music_room_queue_current ON public.music_room_queue USING btree (room_id) WHERE (state = 'current'::text);


--
-- Name: music_room_queue_pending; Type: INDEX; Schema: public; Owner: -
--

CREATE INDEX music_room_queue_pending ON public.music_room_queue USING btree (room_id, "position") WHERE (state = 'queued'::text);


--
-- Name: account account_avatar_media_role; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER account_avatar_media_role BEFORE INSERT OR UPDATE OF avatar_file_id ON public.account FOR EACH ROW EXECUTE FUNCTION public.validate_media_role('avatar_file_id', 'image');


--
-- Name: account account_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER account_updated_at BEFORE UPDATE ON public.account FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: album album_cover_media_role; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER album_cover_media_role BEFORE INSERT OR UPDATE OF cover_file_id ON public.album FOR EACH ROW EXECUTE FUNCTION public.validate_media_role('cover_file_id', 'image');


--
-- Name: album album_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER album_updated_at BEFORE UPDATE ON public.album FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: artist artist_image_media_role; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER artist_image_media_role BEFORE INSERT OR UPDATE OF image_file_id ON public.artist FOR EACH ROW EXECUTE FUNCTION public.validate_media_role('image_file_id', 'image');


--
-- Name: artist artist_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER artist_updated_at BEFORE UPDATE ON public.artist FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: chart chart_cover_media_role; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER chart_cover_media_role BEFORE INSERT OR UPDATE OF cover_file_id ON public.chart FOR EACH ROW EXECUTE FUNCTION public.validate_media_role('cover_file_id', 'image');


--
-- Name: chart chart_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER chart_updated_at BEFORE UPDATE ON public.chart FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: media_file media_file_preserve_category; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER media_file_preserve_category BEFORE UPDATE OF mime_type ON public.media_file FOR EACH ROW EXECUTE FUNCTION public.preserve_media_category();


--
-- Name: media_file media_file_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER media_file_updated_at BEFORE UPDATE ON public.media_file FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: music_room music_room_changed; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER music_room_changed AFTER UPDATE ON public.music_room FOR EACH ROW WHEN (((old.revision IS DISTINCT FROM new.revision) OR (old.closed_at IS DISTINCT FROM new.closed_at) OR (old.lease_until IS DISTINCT FROM new.lease_until))) EXECUTE FUNCTION public.notify_music_room_change();


--
-- Name: playlist playlist_cover_media_role; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER playlist_cover_media_role BEFORE INSERT OR UPDATE OF cover_file_id ON public.playlist FOR EACH ROW EXECUTE FUNCTION public.validate_media_role('cover_file_id', 'image');


--
-- Name: playlist playlist_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER playlist_updated_at BEFORE UPDATE ON public.playlist FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: track track_audio_media_role; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER track_audio_media_role BEFORE INSERT OR UPDATE OF audio_file_id ON public.track FOR EACH ROW EXECUTE FUNCTION public.validate_media_role('audio_file_id', 'audio');


--
-- Name: track track_cover_media_role; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER track_cover_media_role BEFORE INSERT OR UPDATE OF cover_file_id ON public.track FOR EACH ROW EXECUTE FUNCTION public.validate_media_role('cover_file_id', 'image');


--
-- Name: track track_updated_at; Type: TRIGGER; Schema: public; Owner: -
--

CREATE TRIGGER track_updated_at BEFORE UPDATE ON public.track FOR EACH ROW EXECUTE FUNCTION public.set_updated_at();


--
-- Name: account account_avatar_file_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.account
    ADD CONSTRAINT account_avatar_file_fk FOREIGN KEY (avatar_file_id) REFERENCES public.media_file(id) ON UPDATE RESTRICT ON DELETE SET NULL;


--
-- Name: album_artist album_artist_album_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album_artist
    ADD CONSTRAINT album_artist_album_fk FOREIGN KEY (album_id) REFERENCES public.album(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: album_artist album_artist_artist_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album_artist
    ADD CONSTRAINT album_artist_artist_fk FOREIGN KEY (artist_id) REFERENCES public.artist(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: album album_cover_file_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album
    ADD CONSTRAINT album_cover_file_fk FOREIGN KEY (cover_file_id) REFERENCES public.media_file(id) ON UPDATE RESTRICT ON DELETE SET NULL;


--
-- Name: album_track album_track_album_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album_track
    ADD CONSTRAINT album_track_album_fk FOREIGN KEY (album_id) REFERENCES public.album(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: album_track album_track_track_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.album_track
    ADD CONSTRAINT album_track_track_fk FOREIGN KEY (track_id) REFERENCES public.track(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: artist artist_image_file_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.artist
    ADD CONSTRAINT artist_image_file_fk FOREIGN KEY (image_file_id) REFERENCES public.media_file(id) ON UPDATE RESTRICT ON DELETE SET NULL;


--
-- Name: auth_session auth_session_account_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.auth_session
    ADD CONSTRAINT auth_session_account_fk FOREIGN KEY (account_id) REFERENCES public.account(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: chart chart_cover_file_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chart
    ADD CONSTRAINT chart_cover_file_fk FOREIGN KEY (cover_file_id) REFERENCES public.media_file(id) ON UPDATE RESTRICT ON DELETE SET NULL;


--
-- Name: chart_item chart_item_chart_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chart_item
    ADD CONSTRAINT chart_item_chart_fk FOREIGN KEY (chart_id) REFERENCES public.chart(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: chart_item chart_item_track_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.chart_item
    ADD CONSTRAINT chart_item_track_fk FOREIGN KEY (track_id) REFERENCES public.track(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: favorite_track favorite_track_account_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.favorite_track
    ADD CONSTRAINT favorite_track_account_fk FOREIGN KEY (account_id) REFERENCES public.account(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: favorite_track favorite_track_track_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.favorite_track
    ADD CONSTRAINT favorite_track_track_fk FOREIGN KEY (track_id) REFERENCES public.track(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: listening_event listening_event_account_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.listening_event
    ADD CONSTRAINT listening_event_account_fk FOREIGN KEY (account_id) REFERENCES public.account(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: listening_event listening_event_track_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.listening_event
    ADD CONSTRAINT listening_event_track_fk FOREIGN KEY (track_id) REFERENCES public.track(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: music_room_guest music_room_guest_room_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_guest
    ADD CONSTRAINT music_room_guest_room_id_fkey FOREIGN KEY (room_id) REFERENCES public.music_room(id) ON DELETE CASCADE;


--
-- Name: music_room_member music_room_member_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_member
    ADD CONSTRAINT music_room_member_account_id_fkey FOREIGN KEY (account_id) REFERENCES public.account(id) ON DELETE CASCADE;


--
-- Name: music_room_member music_room_member_room_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_member
    ADD CONSTRAINT music_room_member_room_id_fkey FOREIGN KEY (room_id) REFERENCES public.music_room(id) ON DELETE CASCADE;


--
-- Name: music_room music_room_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room
    ADD CONSTRAINT music_room_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.account(id) ON DELETE CASCADE;


--
-- Name: music_room_queue music_room_queue_added_by_account_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_queue
    ADD CONSTRAINT music_room_queue_added_by_account_id_fkey FOREIGN KEY (added_by_account_id) REFERENCES public.account(id) ON DELETE SET NULL;


--
-- Name: music_room_queue music_room_queue_room_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_queue
    ADD CONSTRAINT music_room_queue_room_id_fkey FOREIGN KEY (room_id) REFERENCES public.music_room(id) ON DELETE CASCADE;


--
-- Name: music_room_queue music_room_queue_track_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.music_room_queue
    ADD CONSTRAINT music_room_queue_track_id_fkey FOREIGN KEY (track_id) REFERENCES public.track(id) ON DELETE CASCADE;


--
-- Name: playlist playlist_cover_file_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist
    ADD CONSTRAINT playlist_cover_file_fk FOREIGN KEY (cover_file_id) REFERENCES public.media_file(id) ON UPDATE RESTRICT ON DELETE SET NULL;


--
-- Name: playlist_import playlist_import_owner_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_import
    ADD CONSTRAINT playlist_import_owner_id_fkey FOREIGN KEY (owner_id) REFERENCES public.account(id) ON DELETE CASCADE;


--
-- Name: playlist_import playlist_import_playlist_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_import
    ADD CONSTRAINT playlist_import_playlist_id_fkey FOREIGN KEY (playlist_id) REFERENCES public.playlist(id) ON DELETE SET NULL;


--
-- Name: playlist_item playlist_item_playlist_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_item
    ADD CONSTRAINT playlist_item_playlist_fk FOREIGN KEY (playlist_id) REFERENCES public.playlist(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: playlist_item playlist_item_track_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_item
    ADD CONSTRAINT playlist_item_track_fk FOREIGN KEY (track_id) REFERENCES public.track(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: playlist playlist_owner_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist
    ADD CONSTRAINT playlist_owner_fk FOREIGN KEY (owner_id) REFERENCES public.account(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: playlist_share playlist_share_playlist_id_fkey; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.playlist_share
    ADD CONSTRAINT playlist_share_playlist_id_fkey FOREIGN KEY (playlist_id) REFERENCES public.playlist(id) ON DELETE CASCADE;


--
-- Name: track_artist track_artist_artist_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.track_artist
    ADD CONSTRAINT track_artist_artist_fk FOREIGN KEY (artist_id) REFERENCES public.artist(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: track_artist track_artist_track_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.track_artist
    ADD CONSTRAINT track_artist_track_fk FOREIGN KEY (track_id) REFERENCES public.track(id) ON UPDATE RESTRICT ON DELETE CASCADE;


--
-- Name: track track_audio_file_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.track
    ADD CONSTRAINT track_audio_file_fk FOREIGN KEY (audio_file_id) REFERENCES public.media_file(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- Name: track track_cover_file_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.track
    ADD CONSTRAINT track_cover_file_fk FOREIGN KEY (cover_file_id) REFERENCES public.media_file(id) ON UPDATE RESTRICT ON DELETE SET NULL;


--
-- Name: track track_uploader_fk; Type: FK CONSTRAINT; Schema: public; Owner: -
--

ALTER TABLE ONLY public.track
    ADD CONSTRAINT track_uploader_fk FOREIGN KEY (uploader_id) REFERENCES public.account(id) ON UPDATE RESTRICT ON DELETE RESTRICT;


--
-- PostgreSQL database dump complete
--

\unrestrict KeGCFLQXEm9rUqgDdIrgrb5KdnUFqCMzRMpemb9ndRMmf9Cw85rhZoZigwXO7wy


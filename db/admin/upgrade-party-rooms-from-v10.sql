\set ON_ERROR_STOP on

BEGIN;
SET LOCAL lock_timeout = '5s';
SET LOCAL search_path = public, pg_catalog;
SET LOCAL ROLE music_owner;
LOCK TABLE public.schema_migrations IN ACCESS EXCLUSIVE MODE;

DO $$
BEGIN
    IF (SELECT count(*) FROM public.schema_migrations) <> 1
        OR NOT EXISTS (SELECT FROM public.schema_migrations WHERE version = 10 AND NOT dirty) THEN
        RAISE EXCEPTION 'expected legacy deployed schema version 10 with dirty=false';
    END IF;
    IF to_regclass('public.music_room') IS NOT NULL THEN
        RAISE EXCEPTION 'music_room already exists at version 10';
    END IF;
END
$$;

\ir ../migrations/000011_party_rooms.up.sql
UPDATE public.schema_migrations SET version = 11 WHERE version = 10;

COMMIT;

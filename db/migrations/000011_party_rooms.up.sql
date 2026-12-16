CREATE TABLE music_room (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id uuid NOT NULL REFERENCES account (id) ON DELETE CASCADE,
    invite uuid NOT NULL DEFAULT gen_random_uuid(),
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 60),
    created_at timestamptz NOT NULL DEFAULT now(),
    expires_at timestamptz NOT NULL DEFAULT (now() + interval '12 hours'),
    closed_at timestamptz,
    revision bigint NOT NULL DEFAULT 1,
    lease_id uuid,
    lease_until timestamptz,
    playing boolean NOT NULL DEFAULT false
);

CREATE UNIQUE INDEX music_room_open_owner ON music_room (owner_id) WHERE closed_at IS NULL;
CREATE INDEX music_room_expiry ON music_room (expires_at);

CREATE TABLE music_room_guest (
    room_id uuid NOT NULL REFERENCES music_room (id) ON DELETE CASCADE,
    token_hash bytea NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 32),
    submitted_at timestamptz,
    PRIMARY KEY (room_id, token_hash)
);

CREATE TABLE music_room_queue (
    room_id uuid NOT NULL REFERENCES music_room (id) ON DELETE CASCADE,
    id uuid NOT NULL,
    track_id uuid NOT NULL REFERENCES track (id) ON DELETE CASCADE,
    added_by text NOT NULL CHECK (char_length(added_by) BETWEEN 1 AND 32),
    position bigint NOT NULL,
    state text NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'current', 'played', 'removed')),
    PRIMARY KEY (room_id, id)
);

CREATE INDEX music_room_queue_pending ON music_room_queue (room_id, position) WHERE state = 'queued';
CREATE UNIQUE INDEX music_room_queue_current ON music_room_queue (room_id) WHERE state = 'current';

DO $$
BEGIN
    IF EXISTS (SELECT FROM pg_roles WHERE rolname = 'music_api') THEN
        GRANT SELECT, INSERT, UPDATE, DELETE ON music_room TO music_api;
        GRANT SELECT, INSERT, UPDATE ON music_room_guest TO music_api;
        GRANT SELECT, INSERT, UPDATE ON music_room_queue TO music_api;
    END IF;
END
$$;

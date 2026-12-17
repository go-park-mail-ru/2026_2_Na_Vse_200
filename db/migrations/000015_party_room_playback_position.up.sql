ALTER TABLE music_room
    ADD COLUMN playback_position_ms bigint NOT NULL DEFAULT 0 CHECK (playback_position_ms >= 0),
    ADD COLUMN playback_updated_at timestamptz NOT NULL DEFAULT now();

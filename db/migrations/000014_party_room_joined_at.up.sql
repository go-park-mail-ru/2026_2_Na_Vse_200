ALTER TABLE music_room_member ADD COLUMN joined_at timestamptz;

UPDATE music_room_member m SET joined_at = COALESCE(m.submitted_at, r.created_at)
FROM music_room r WHERE r.id = m.room_id;

ALTER TABLE music_room_member
    ALTER COLUMN joined_at SET NOT NULL,
    ALTER COLUMN joined_at SET DEFAULT clock_timestamp();

CREATE INDEX music_room_member_account_joined
    ON music_room_member (account_id, joined_at DESC);

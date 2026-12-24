CREATE INDEX playlist_owner_created_idx ON playlist (owner_id, created_at DESC, id);

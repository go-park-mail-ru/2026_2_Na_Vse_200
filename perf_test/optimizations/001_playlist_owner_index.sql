-- Apply only after the baseline confirms the owner lookup/sort bottleneck.
CREATE INDEX playlist_owner_created_idx ON playlist (owner_id, created_at DESC, id);
ANALYZE playlist;

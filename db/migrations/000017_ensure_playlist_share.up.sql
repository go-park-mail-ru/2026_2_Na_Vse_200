-- Databases upgraded on dev from 8 to 11-16 skipped migration 9.
CREATE TABLE IF NOT EXISTS playlist_share (
 playlist_id uuid PRIMARY KEY REFERENCES playlist(id) ON DELETE CASCADE,
 token text NOT NULL UNIQUE CHECK (token ~ '^[A-Za-z0-9_-]{43}$')
);

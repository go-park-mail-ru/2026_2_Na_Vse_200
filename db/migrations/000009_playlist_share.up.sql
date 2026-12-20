CREATE TABLE playlist_share (
 playlist_id uuid PRIMARY KEY REFERENCES playlist(id) ON DELETE CASCADE,
 token text NOT NULL UNIQUE CHECK (token ~ '^[A-Za-z0-9_-]{43}$')
);

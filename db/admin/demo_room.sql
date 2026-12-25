-- Local Docker only. Requires the three existing WAVs in media/audio/demo.
BEGIN;
DO $$
DECLARE
    owner_id uuid;
    sample record;
    artist_key uuid;
    album_key uuid;
    file_key uuid;
    track_key uuid;
BEGIN
    SELECT id INTO STRICT owner_id FROM account WHERE system_key = 'catalog_owner';
    FOR sample IN SELECT * FROM (VALUES
        ('378fa778-7808-5f6b-9c5f-51d898d83a6f', 'Luna Test', 'First Light', 'Morning Signal', 1),
        ('b1a5ee8c-dcf5-5d6f-a403-1661cb38cddf', 'Luna Test', 'First Light', 'Open Window', 2),
        ('e1c3ff02-876c-5361-b422-5f8d23fd438d', 'Orbit Demo', 'Night Route', 'Last Station', 1)
    ) AS demo(file_id, artist_name, album_title, track_title, number)
    LOOP
        artist_key := md5('room-demo-artist:' || sample.artist_name)::uuid;
        album_key := md5('room-demo-album:' || sample.album_title)::uuid;
        track_key := md5('room-demo-track:' || sample.file_id)::uuid;
        INSERT INTO artist(id,name) VALUES (artist_key,sample.artist_name) ON CONFLICT DO NOTHING;
        INSERT INTO album(id,title,release_date) VALUES (album_key,sample.album_title,DATE '2026-01-01') ON CONFLICT DO NOTHING;
        INSERT INTO album_artist(album_id,artist_id) VALUES (album_key,artist_key) ON CONFLICT DO NOTHING;
        INSERT INTO media_file(storage_key,mime_type,byte_size,duration_ms)
            VALUES ('audio/demo/' || sample.file_id || '.wav','audio/wav',128044,8000)
            ON CONFLICT (storage_key) DO NOTHING;
        SELECT id INTO STRICT file_key FROM media_file WHERE storage_key='audio/demo/' || sample.file_id || '.wav';
        INSERT INTO track(id,uploader_id,title,audio_file_id,status)
            VALUES (track_key,owner_id,sample.track_title,file_key,'published') ON CONFLICT (id) DO NOTHING;
        INSERT INTO track_artist(track_id,artist_id) VALUES (track_key,artist_key) ON CONFLICT DO NOTHING;
        IF NOT EXISTS (SELECT 1 FROM album_track WHERE album_id=album_key AND track_id=track_key) THEN
            INSERT INTO album_track(album_id,track_id,track_number) VALUES (album_key,track_key,sample.number);
        END IF;
    END LOOP;
END $$;
COMMIT;

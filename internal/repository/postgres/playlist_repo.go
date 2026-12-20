package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
	"uuid"

	"2026_2_Na_Vse_200/internal/usecase/playlist"
	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const _playlistColumns = `p.id::text, p.title, p.description, p.cover_file_id::text`

const ownerPlaylistColumns = _playlistColumns + `,
 EXISTS (SELECT 1 FROM playlist_share ps WHERE ps.playlist_id = p.id) AS is_shared`

type playlistLock uint8

const (
	_playlistRead playlistLock = iota + 1
	_playlistForUpdate
)

type trackAvailability uint8

const (
	_requirePublishedTracks trackAvailability = iota + 1
	_skipUnavailableTracks
)

// PlaylistRepo stores playlists and cover metadata in PostgreSQL.
type PlaylistRepo struct {
	pool dbPool
}

func NewPlaylistRepo(pool *pgxpool.Pool) *PlaylistRepo {
	return &PlaylistRepo{pool: pool}
}

func scanPlaylist(row pgx.Row, target *models.PlaylistPage, extra ...any) error {
	fields := []any{&target.ID, &target.Title, &target.Description, &target.CoverFileID}
	err := row.Scan(append(fields, extra...)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return models.ErrPlaylistNotFound
	}
	return err
}

// List returns playlist cards for the given owner.
func (r *PlaylistRepo) List(ctx context.Context, owner models.UserID) ([]models.PlaylistPage, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.list")
	rows, err := r.pool.Query(ctx, `
		SELECT `+_playlistColumns+`, (
			SELECT count(*) FROM playlist_item pi JOIN track t ON t.id = pi.track_id
			WHERE pi.playlist_id = p.id AND t.status = 'published'
		)
		FROM playlist p WHERE p.owner_id = $1::uuid ORDER BY p.created_at DESC, p.id`, string(owner))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]models.PlaylistPage, 0)
	for rows.Next() {
		var playlist models.PlaylistPage
		if err := scanPlaylist(rows, &playlist, &playlist.TrackCount); err != nil {
			return nil, err
		}
		items = append(items, playlist)
	}
	return items, rows.Err()
}

func playlistForOwner(
	ctx context.Context,
	tx pgx.Tx,
	owner models.UserID,
	id string,
	lock playlistLock,
) (models.PlaylistPage, error) {
	var playlist models.PlaylistPage
	if !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		return playlist, models.ErrPlaylistNotFound
	}
	const query = `
		SELECT ` + ownerPlaylistColumns + ` FROM playlist p
		WHERE p.owner_id = $1::uuid AND p.id = COALESCE(
			(SELECT id FROM playlist WHERE owner_id = $1::uuid AND id = $2::uuid),
			(SELECT playlist_id FROM playlist_import WHERE owner_id = $1::uuid AND legacy_id = $3)
		)`
	var canonical *string
	if parsed, err := uuid.Parse(id); err == nil {
		value := parsed.String()
		canonical = &value
	}
	statement := query
	if lock == _playlistForUpdate {
		statement += " FOR UPDATE"
	}
	err := scanPlaylist(tx.QueryRow(ctx, statement, string(owner), canonical, id), &playlist, &playlist.IsShared)
	return playlist, err
}

func withPlaylistTracks(ctx context.Context, db catalogReader, playlist models.PlaylistPage) (models.PlaylistPage, error) {
	tracks, err := readTracks(ctx, db, `
		WITH selected_tracks AS (
			SELECT t.*, pi.position FROM playlist_item pi JOIN track t ON t.id = pi.track_id
			WHERE pi.playlist_id = $1::uuid AND t.status = 'published'
		)`+_trackProjection+` ORDER BY t.position, a.name, a.id`, string(playlist.ID))
	playlist.Tracks = tracks
	playlist.TrackCount = len(tracks)
	return playlist, err
}

// Get returns a playlist and its tracks by current or legacy ID.
func (r *PlaylistRepo) Get(ctx context.Context, owner models.UserID, id string) (models.PlaylistPage, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.get")
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return models.PlaylistPage{}, err
	}
	defer tx.Rollback(ctx)
	playlist, err := playlistForOwner(ctx, tx, owner, id, _playlistRead)
	if err != nil {
		return playlist, err
	}
	return withPlaylistTracks(ctx, tx, playlist)
}

// FindImport reads a completed import before the usecase saves a new cover.
func (r *PlaylistRepo) FindImport(
	ctx context.Context,
	owner models.UserID,
	legacyID string,
) (models.PlaylistImportResult, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.import.find")
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return models.PlaylistImportResult{}, err
	}
	defer tx.Rollback(ctx)
	return readPlaylistImport(ctx, tx, owner, legacyID, _playlistRead)
}

// Write stores playlist changes and cover metadata in the same transaction.
func (r *PlaylistRepo) Write(
	ctx context.Context,
	owner models.UserID,
	write playlist.WriteInput,
) (playlist.WriteResult, error) {
	operation := "playlist.save"
	if write.LegacyID != "" {
		operation = "playlist.import"
	}
	ctx = postgres.WithDBOperation(ctx, operation)
	var result playlist.WriteResult
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return result, fmt.Errorf("begin playlist write: %w", err)
	}
	defer tx.Rollback(ctx)

	if write.LegacyID != "" {
		tag, err := tx.Exec(ctx, `
			INSERT INTO playlist_import (owner_id, legacy_id) VALUES ($1::uuid, $2)
			ON CONFLICT DO NOTHING`, string(owner), write.LegacyID)
		if err != nil {
			return result, fmt.Errorf("reserve playlist import: %w", err)
		}
		if tag.RowsAffected() == 0 {
			result.Import, err = readPlaylistImport(ctx, tx, owner, write.LegacyID, _playlistForUpdate)
			return result, err
		}
	}

	var page models.PlaylistPage
	if write.ID != "" {
		page, err = playlistForOwner(ctx, tx, owner, write.ID, _playlistForUpdate)
		if err != nil {
			return result, err
		}
	}

	previousCover := page.CoverFileID
	if write.Cover != nil {
		var newCover models.MediaFileID
		err := tx.QueryRow(ctx, `
			INSERT INTO media_file (storage_key, mime_type, byte_size) VALUES ($1, $2, $3)
			RETURNING id::text`, write.Cover.StorageKey, write.Cover.MIMEType, write.Cover.ByteSize).Scan(&newCover)
		if err != nil {
			return result, fmt.Errorf("insert playlist cover metadata: %w", err)
		}
		page.CoverFileID = &newCover
	}
	if err := writePlaylist(ctx, tx, owner, &page, write.Name, write.Description); err != nil {
		return result, err
	}

	if write.LegacyID != "" {
		result.Import.SkippedTrackIDs, err = appendPlaylistTracks(ctx, tx, page.ID, write.TrackIDs, _skipUnavailableTracks)
		if err != nil {
			return result, err
		}
		if _, err := tx.Exec(ctx, `
			UPDATE playlist_import SET playlist_id = $3::uuid, skipped_track_ids = $4
			WHERE owner_id = $1::uuid AND legacy_id = $2`,
			string(owner), write.LegacyID, string(page.ID), result.Import.SkippedTrackIDs,
		); err != nil {
			return result, fmt.Errorf("complete playlist import: %w", err)
		}
	}
	result.Import.Playlist, err = withPlaylistTracks(ctx, tx, page)
	if err != nil {
		return result, err
	}

	if write.Cover != nil {
		result.OldCoverKey, err = deletePlaylistCover(ctx, tx, previousCover)
		if err != nil {
			return result, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		if !errors.Is(err, pgx.ErrTxCommitRollback) {
			return result, fmt.Errorf("%w: %w", playlist.ErrCommitUnknown, err)
		}
		return result, fmt.Errorf("commit playlist write: %w", err)
	}
	result.Import.Created = write.ID == ""
	return result, nil
}

func readPlaylistImport(
	ctx context.Context,
	tx pgx.Tx,
	owner models.UserID,
	legacyID string,
	lock playlistLock,
) (models.PlaylistImportResult, error) {
	var (
		canonical *string
		result    models.PlaylistImportResult
	)
	if err := tx.QueryRow(ctx, `
		SELECT playlist_id::text, skipped_track_ids FROM playlist_import
		WHERE owner_id = $1::uuid AND legacy_id = $2`, string(owner), legacyID).
		Scan(&canonical, &result.SkippedTrackIDs); errors.Is(err, pgx.ErrNoRows) {
		if lock == _playlistRead {
			return result, models.ErrPlaylistNotFound
		}
		return result, models.ErrPlaylistImportDeleted
	} else if err != nil {
		return result, fmt.Errorf("read playlist import: %w", err)
	}
	if canonical == nil {
		return result, models.ErrPlaylistImportDeleted
	}
	page, err := playlistForOwner(ctx, tx, owner, *canonical, lock)
	if errors.Is(err, models.ErrPlaylistNotFound) {
		return result, models.ErrPlaylistImportDeleted
	}
	if err != nil {
		return result, err
	}
	result.Playlist, err = withPlaylistTracks(ctx, tx, page)
	return result, err
}

func writePlaylist(
	ctx context.Context,
	tx pgx.Tx,
	owner models.UserID,
	page *models.PlaylistPage,
	name, description string,
) error {
	if page.ID == "" {
		return scanPlaylist(tx.QueryRow(ctx, `
			INSERT INTO playlist AS p (owner_id, title, description, cover_file_id)
			VALUES ($1::uuid, $2, $3, $4::uuid) RETURNING `+ownerPlaylistColumns,
			string(owner), name, description, page.CoverFileID,
		), page, &page.IsShared)
	}
	return scanPlaylist(tx.QueryRow(ctx, `
		UPDATE playlist AS p
		SET title = $2, description = $3, cover_file_id = $4::uuid, revision = revision + 1
		WHERE p.id = $1::uuid RETURNING `+ownerPlaylistColumns,
		string(page.ID), name, description, page.CoverFileID,
	), page, &page.IsShared)
}

func appendPlaylistTracks(
	ctx context.Context,
	tx pgx.Tx,
	playlist models.PlaylistID,
	ids []string,
	availability trackAvailability,
) ([]string, error) {
	available := make([]string, 0, len(ids))
	skipped := make([]string, 0)
	seen := make(map[string]bool, len(ids))
	for _, raw := range ids {
		id, err := uuid.Parse(raw)
		if err != nil {
			if availability == _requirePublishedTracks {
				return nil, models.ErrTrackNotFound
			}
			if !seen[raw] {
				skipped = append(skipped, raw)
				seen[raw] = true
			}
			continue
		}
		if key := id.String(); !seen[key] {
			seen[key] = true
			available = append(available, key)
		}
	}

	const query = `
		WITH requested AS (
			SELECT id, position FROM unnest($2::uuid[]) WITH ORDINALITY AS request(id, position)
		), inserted AS (
			INSERT INTO playlist_item (playlist_id, track_id, position)
			SELECT $1::uuid, t.id, baseline.last_position + row_number() OVER (ORDER BY r.position)
			FROM requested r JOIN track t ON t.id = r.id AND t.status = 'published'
			CROSS JOIN (
				SELECT COALESCE(max(position), 0) AS last_position FROM playlist_item WHERE playlist_id = $1::uuid
			) AS baseline
			WHERE NOT EXISTS (
				SELECT 1 FROM playlist_item pi WHERE pi.playlist_id = $1::uuid AND pi.track_id = t.id
			)
		)
		SELECT COALESCE(array_agg(r.id::text ORDER BY r.position), '{}')
		FROM requested r
		WHERE NOT EXISTS (SELECT 1 FROM track t WHERE t.id = r.id AND t.status = 'published')`
	var unavailable []string
	if err := tx.QueryRow(ctx, query, string(playlist), available).Scan(&unavailable); err != nil {
		return nil, err
	}
	if availability == _requirePublishedTracks && len(unavailable) > 0 {
		return nil, models.ErrTrackNotFound
	}
	return append(skipped, unavailable...), nil
}

// ChangeTracks appends or removes tracks while holding the playlist row lock.
func (r *PlaylistRepo) ChangeTracks(
	ctx context.Context,
	owner models.UserID,
	id string,
	change models.PlaylistTrackChange,
) (models.PlaylistPage, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.tracks.change")
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return models.PlaylistPage{}, err
	}
	defer tx.Rollback(ctx)
	playlist, err := playlistForOwner(ctx, tx, owner, id, _playlistForUpdate)
	if err != nil {
		return playlist, err
	}
	if change.Remove != "" {
		_, err = tx.Exec(ctx, `
			DELETE FROM playlist_item WHERE playlist_id = $1::uuid AND track_id = $2::uuid
		`, string(playlist.ID), string(change.Remove))
	} else {
		_, err = appendPlaylistTracks(ctx, tx, playlist.ID, change.Add, _requirePublishedTracks)
	}
	if err != nil {
		return playlist, err
	}
	if _, err := tx.Exec(ctx, "UPDATE playlist SET revision = revision + 1 WHERE id = $1::uuid", string(playlist.ID)); err != nil {
		return playlist, err
	}
	playlist, err = withPlaylistTracks(ctx, tx, playlist)
	if err != nil {
		return playlist, err
	}
	return playlist, tx.Commit(ctx)
}

// Delete removes a playlist and returns the storage key after the transaction commits.
func (r *PlaylistRepo) Delete(ctx context.Context, owner models.UserID, id string) (string, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.delete")
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	playlist, err := playlistForOwner(ctx, tx, owner, id, _playlistForUpdate)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM playlist WHERE id = $1::uuid", string(playlist.ID)); err != nil {
		return "", err
	}
	key, err := deletePlaylistCover(ctx, tx, playlist.CoverFileID)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", fmt.Errorf("commit playlist deletion: %w", err)
	}
	return key, nil
}

func deletePlaylistCover(ctx context.Context, tx pgx.Tx, cover *models.MediaFileID) (string, error) {
	if cover == nil {
		return "", nil
	}
	var key string
	err := tx.QueryRow(ctx, `
		DELETE FROM media_file WHERE id = $1::uuid AND storage_key LIKE $2
		RETURNING storage_key`, string(*cover), models.PlaylistCoverPrefix+"%",
	).Scan(&key)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("delete previous playlist cover: %w", err)
	}
	return key, nil
}

// Cover returns the cover metadata when the playlist belongs to the given owner.
func (r *PlaylistRepo) Cover(ctx context.Context, owner models.UserID, id, fileID string) (models.MediaFile, error) {
	parsed, err := uuid.Parse(fileID)
	if err != nil {
		return models.MediaFile{}, models.ErrPlaylistNotFound
	}
	fileID = parsed.String()
	ctx = postgres.WithDBOperation(ctx, "playlist.cover")
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return models.MediaFile{}, err
	}
	defer tx.Rollback(ctx)
	playlist, err := playlistForOwner(ctx, tx, owner, id, _playlistRead)
	if err != nil {
		return models.MediaFile{}, err
	}
	if playlist.CoverFileID == nil || string(*playlist.CoverFileID) != fileID {
		return models.MediaFile{}, models.ErrPlaylistNotFound
	}
	return scanMediaFile(tx.QueryRow(ctx, `
		SELECT id::text, storage_key, mime_type, byte_size, duration_ms, created_at, updated_at
		FROM media_file WHERE id = $1::uuid`, fileID))
}

package postgres

import (
	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/postgres"
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// SetShare serializes creation and revocation on the owner row. Empty token revokes access.
func (r *PlaylistRepo) SetShare(ctx context.Context, owner models.UserID, id, token string) (string, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.share")
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	page, err := playlistForOwner(ctx, tx, owner, id, _playlistForUpdate)
	if err != nil {
		return "", err
	}
	key := string(page.ID)
	if token == "" {
		_, err = tx.Exec(ctx, "DELETE FROM playlist_share WHERE playlist_id=$1::uuid", key)
	} else {
		var existing string
		err = tx.QueryRow(ctx, "SELECT token FROM playlist_share WHERE playlist_id=$1::uuid", key).Scan(&existing)
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = tx.Exec(ctx, "INSERT INTO playlist_share (playlist_id,token) VALUES ($1::uuid,$2)", key, token)
		} else {
			token = existing
		}
	}
	if err != nil {
		return "", err
	}
	return token, tx.Commit(ctx)
}

const shareJoin = " FROM playlist p JOIN playlist_share s ON s.playlist_id=p.id WHERE s.token=$1"

func (r *PlaylistRepo) Shared(ctx context.Context, token string) (models.PlaylistPage, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.shared")
	var page models.PlaylistPage
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return page, err
	}
	defer tx.Rollback(ctx)
	if err = scanPlaylist(tx.QueryRow(ctx, "SELECT "+_playlistColumns+shareJoin, token), &page); err != nil {
		return page, err
	}
	return withPlaylistTracks(ctx, tx, page)
}

func (r *PlaylistRepo) SharedCover(ctx context.Context, token string) (models.MediaFile, error) {
	ctx = postgres.WithDBOperation(ctx, "playlist.shared_cover")
	return scanMediaFile(r.pool.QueryRow(ctx, `
SELECT id::text, storage_key, mime_type, byte_size, duration_ms, created_at, updated_at
FROM media_file WHERE id=(SELECT p.cover_file_id`+shareJoin+") AND starts_with(storage_key,$2)", token, models.PlaylistCoverPrefix))
}

package postgres

import (
	"context"
	"errors"
	"fmt"

	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/postgres"
	"2026_2_Na_Vse_200/pkg/validation"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ArtistRepo struct{ pool *pgxpool.Pool }

func NewArtistRepo(pool *pgxpool.Pool) *ArtistRepo { return &ArtistRepo{pool: pool} }

func (r *ArtistRepo) GetByID(ctx context.Context, id models.ArtistID) (models.Artist, error) {
	ctx = postgres.WithDBOperation(ctx, "artists.get_by_id")
	const query = `
 SELECT id::text, name, biography, image_file_id::text
 FROM artist WHERE id = $1::uuid`
	var artist models.Artist
	var image *string
	err := r.pool.QueryRow(ctx, query, string(id)).Scan(&artist.ID, &artist.Name, &artist.Biography, &image)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidID(err) {
		return models.Artist{}, models.ErrArtistNotFound
	}
	if err != nil {
		return models.Artist{}, fmt.Errorf("read artist: %w", err)
	}
	if image != nil {
		fileID := models.MediaFileID(*image)
		artist.ImageFileID = &fileID
	}
	return artist, nil
}

func (r *ArtistRepo) Tracks(ctx context.Context, id models.ArtistID, limit, offset int) ([]models.Track, error) {
	ctx = postgres.WithDBOperation(ctx, "artists.tracks")
	const query = `
 WITH selected_tracks AS (
  SELECT t.id, t.title, t.audio_file_id, t.cover_file_id, t.created_at
  FROM track t
  JOIN track_artist ta ON ta.track_id = t.id
  WHERE ta.artist_id = $1::uuid AND t.status = 'published'
  ORDER BY t.created_at DESC, t.id LIMIT $2 OFFSET $3
 )
 SELECT t.id::text, t.title, audio.duration_ms, t.cover_file_id::text, a.id::text, a.name
 FROM selected_tracks t
 JOIN media_file audio ON audio.id = t.audio_file_id
 LEFT JOIN track_artist ta ON ta.track_id = t.id
 LEFT JOIN artist a ON a.id = ta.artist_id
 ORDER BY t.created_at DESC, t.id, a.name, a.id`
	if !validation.ValidPagination(limit, offset) {
		return nil, fmt.Errorf("invalid pagination")
	}
	return readTracks(ctx, r.pool, query, string(id), limit, offset)
}

func (r *ArtistRepo) Albums(ctx context.Context, id models.ArtistID, limit, offset int) ([]models.Album, error) {
	ctx = postgres.WithDBOperation(ctx, "artists.albums")
	const query = `
 WITH selected_albums AS (
  SELECT al.id, al.title, al.release_date, al.cover_file_id, al.created_at
  FROM album al
  JOIN album_artist aa ON aa.album_id = al.id
  WHERE aa.artist_id = $1::uuid
  ORDER BY al.created_at DESC, al.id LIMIT $2 OFFSET $3
 )
 SELECT al.id::text, al.title, al.release_date, al.cover_file_id::text, a.id::text, a.name
 FROM selected_albums al
 LEFT JOIN album_artist aa ON aa.album_id = al.id
 LEFT JOIN artist a ON a.id = aa.artist_id
 ORDER BY al.created_at DESC, al.id, a.name, a.id`
	if !validation.ValidPagination(limit, offset) {
		return nil, fmt.Errorf("invalid pagination")
	}
	return readAlbums(ctx, r.pool, query, string(id), limit, offset)
}

func isInvalidID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

type catalogReader interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func readTracks(ctx context.Context, pool catalogReader, query string, args ...any) ([]models.Track, error) {
	tracks := make([]models.Track, 0)
	rows, err := pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("select tracks: %w", err)
	}
	defer rows.Close()

	trackIndexes := make(map[models.TrackID]int)
	for rows.Next() {
		var (
			track                models.Track
			id                   string
			coverID              *string
			artistID, artistName *string
		)
		if err := rows.Scan(&id, &track.Title, &track.DurationMS, &coverID, &artistID, &artistName); err != nil {
			return nil, fmt.Errorf("scan track: %w", err)
		}
		track.ID = models.TrackID(id)
		if coverID != nil {
			fileID := models.MediaFileID(*coverID)
			track.CoverFileID = &fileID
		}

		index, exists := trackIndexes[track.ID]
		if !exists {
			track.Artists = make([]models.ArtistRef, 0)
			index = len(tracks)
			trackIndexes[track.ID] = index
			tracks = append(tracks, track)
		}

		if artistID != nil && artistName != nil {
			tracks[index].Artists = append(tracks[index].Artists, models.ArtistRef{
				ID:   models.ArtistID(*artistID),
				Name: *artistName,
			})
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read tracks: %w", err)
	}

	return tracks, nil
}

func readAlbums(ctx context.Context, pool catalogReader, query string, args ...any) ([]models.Album, error) {
	albums := make([]models.Album, 0)
	rows, err := pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("select albums: %w", err)
	}
	defer rows.Close()

	albumIndexes := make(map[models.AlbumID]int)
	for rows.Next() {
		var (
			album                models.Album
			id                   string
			coverID              *string
			artistID, artistName *string
		)
		if err := rows.Scan(&id, &album.Title, &album.ReleaseDate, &coverID, &artistID, &artistName); err != nil {
			return nil, fmt.Errorf("scan album: %w", err)
		}
		album.ID = models.AlbumID(id)
		if coverID != nil {
			fileID := models.MediaFileID(*coverID)
			album.CoverFileID = &fileID
		}

		index, exists := albumIndexes[album.ID]
		if !exists {
			album.Artists = make([]models.ArtistRef, 0)
			index = len(albums)
			albumIndexes[album.ID] = index
			albums = append(albums, album)
		}

		if artistID != nil && artistName != nil {
			albums[index].Artists = append(albums[index].Artists, models.ArtistRef{
				ID:   models.ArtistID(*artistID),
				Name: *artistName,
			})
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read albums: %w", err)
	}

	return albums, nil
}

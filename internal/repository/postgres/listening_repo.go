package postgres

import (
	"context"
	"fmt"
	"time"

	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type ListeningRepo struct {
	pool dbPool
}

func NewListeningRepo(pool *pgxpool.Pool) *ListeningRepo {
	return &ListeningRepo{pool: pool}
}

func (r *ListeningRepo) Record(ctx context.Context, event models.ListeningEvent) error {
	ctx = postgres.WithDBOperation(ctx, "listening.record")
	const query = `
		WITH published AS (
			SELECT id FROM track WHERE id = $3::uuid AND status = 'published'
		), saved AS (
			INSERT INTO listening_event (id, account_id, track_id, started_at, listened_ms)
			SELECT $1::uuid, $2::uuid, id, $4, $5 FROM published
			ON CONFLICT (id) DO UPDATE
			SET listened_ms = GREATEST(listening_event.listened_ms, EXCLUDED.listened_ms)
			WHERE listening_event.account_id = EXCLUDED.account_id
			  AND listening_event.track_id = EXCLUDED.track_id
			  AND listening_event.started_at = EXCLUDED.started_at
			RETURNING id
		)
		SELECT EXISTS(SELECT 1 FROM published), EXISTS(SELECT 1 FROM saved)`
	var published, saved bool
	err := r.pool.QueryRow(ctx, query, string(event.ID), string(event.AccountID), string(event.TrackID), event.StartedAt, event.ListenedMS).Scan(&published, &saved)
	if err != nil {
		return fmt.Errorf("record listening event: %w", err)
	}
	if !published {
		return models.ErrTrackNotFound
	}
	if !saved {
		return models.ErrListeningConflict
	}
	return nil
}

const listeningEventsQuery = `
	WITH events AS (
		SELECT e.track_id, e.started_at, e.listened_ms FROM listening_event e
		JOIN track t ON t.id = e.track_id AND t.status = 'published'
		WHERE e.account_id = $1::uuid AND e.started_at >= $2 AND e.started_at < $3
		  AND e.listened_ms >= 30000
	)`

func (r *ListeningRepo) Stats(ctx context.Context, userID models.UserID, from, to time.Time, timezone string) (models.ListeningStats, error) {
	ctx = postgres.WithDBOperation(ctx, "listening.stats")
	tx, err := r.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return models.ListeningStats{}, fmt.Errorf("begin listening stats: %w", err)
	}
	defer tx.Rollback(ctx)

	args := []any{string(userID), from, to}
	var stats models.ListeningStats
	const summary = listeningEventsQuery + `
		SELECT COALESCE(SUM(listened_ms), 0)::bigint, COUNT(*), COUNT(DISTINCT track_id),
			(SELECT COUNT(DISTINCT ta.artist_id) FROM events e JOIN track_artist ta ON ta.track_id = e.track_id)
		FROM events`
	err = tx.QueryRow(ctx, summary, args...).Scan(&stats.ListeningMS, &stats.PlayCount, &stats.UniqueTracks, &stats.UniqueArtists)
	if err != nil {
		return models.ListeningStats{}, fmt.Errorf("listening summary: %w", err)
	}
	stats.TopTracks, err = readListeningTracks(ctx, tx, args...)
	if err != nil {
		return models.ListeningStats{}, err
	}
	stats.TopArtists, err = readListeningArtists(ctx, tx, args...)
	if err != nil {
		return models.ListeningStats{}, err
	}
	stats.TimeGroups, err = readListeningTimeGroups(ctx, tx, append(args, timezone)...)
	if err != nil {
		return models.ListeningStats{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return models.ListeningStats{}, fmt.Errorf("commit listening stats: %w", err)
	}
	return stats, nil
}

func readListeningTracks(ctx context.Context, db catalogReader, args ...any) ([]models.ListeningTrack, error) {
	const query = listeningEventsQuery + `,
		ranked AS (
			SELECT track_id, COUNT(*) AS play_count FROM events
			GROUP BY track_id ORDER BY play_count DESC, track_id LIMIT 5
		)
		SELECT t.id::text, t.title, audio.duration_ms, t.cover_file_id::text,
			a.id::text, a.name, ranked.play_count
		FROM ranked
		JOIN track t ON t.id = ranked.track_id
		JOIN media_file audio ON audio.id = t.audio_file_id
		LEFT JOIN track_artist ta ON ta.track_id = t.id
		LEFT JOIN artist a ON a.id = ta.artist_id
		ORDER BY ranked.play_count DESC, t.id, a.name, a.id`
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listening top tracks: %w", err)
	}
	defer rows.Close()
	tracks := make([]models.ListeningTrack, 0, 5)
	for rows.Next() {
		var item models.ListeningTrack
		var id string
		var cover, artistID, artistName *string
		err := rows.Scan(&id, &item.Track.Title, &item.Track.DurationMS, &cover, &artistID, &artistName, &item.PlayCount)
		if err != nil {
			return nil, fmt.Errorf("scan listening track: %w", err)
		}
		item.Track.ID = models.TrackID(id)
		if cover != nil {
			fileID := models.MediaFileID(*cover)
			item.Track.CoverFileID = &fileID
		}
		if len(tracks) == 0 || tracks[len(tracks)-1].Track.ID != item.Track.ID {
			item.Track.Artists = make([]models.ArtistRef, 0)
			tracks = append(tracks, item)
		}
		if artistID != nil && artistName != nil {
			track := &tracks[len(tracks)-1].Track
			track.Artists = append(track.Artists, models.ArtistRef{ID: models.ArtistID(*artistID), Name: *artistName})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read listening tracks: %w", err)
	}
	return tracks, nil
}

func readListeningArtists(ctx context.Context, db catalogReader, args ...any) ([]models.ListeningArtist, error) {
	const query = listeningEventsQuery + `,
		ranked AS (
			SELECT ta.artist_id, COUNT(*) AS play_count FROM events e
			JOIN track_artist ta ON ta.track_id = e.track_id
			GROUP BY ta.artist_id ORDER BY play_count DESC, ta.artist_id LIMIT 5
		)
		SELECT a.id::text, a.name, a.image_file_id::text, ranked.play_count
		FROM ranked JOIN artist a ON a.id = ranked.artist_id
		ORDER BY ranked.play_count DESC, a.id`
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listening top artists: %w", err)
	}
	defer rows.Close()
	artists := make([]models.ListeningArtist, 0, 5)
	for rows.Next() {
		var item models.ListeningArtist
		var id string
		var image *string
		if err := rows.Scan(&id, &item.Artist.Name, &image, &item.PlayCount); err != nil {
			return nil, fmt.Errorf("scan listening artist: %w", err)
		}
		item.Artist.ID = models.ArtistID(id)
		if image != nil {
			fileID := models.MediaFileID(*image)
			item.Artist.ImageFileID = &fileID
		}
		artists = append(artists, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read listening artists: %w", err)
	}
	return artists, nil
}

func readListeningTimeGroups(ctx context.Context, db catalogReader, args ...any) ([]models.ListeningTimeGroup, error) {
	const query = listeningEventsQuery + `
		SELECT EXTRACT(ISODOW FROM started_at AT TIME ZONE $4::text)::int,
			EXTRACT(HOUR FROM started_at AT TIME ZONE $4::text)::int, SUM(listened_ms)::bigint
		FROM events GROUP BY 1, 2 ORDER BY 1, 2`
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("listening time groups: %w", err)
	}
	defer rows.Close()
	groups := make([]models.ListeningTimeGroup, 0)
	for rows.Next() {
		var group models.ListeningTimeGroup
		if err := rows.Scan(&group.Weekday, &group.Hour, &group.ListeningMS); err != nil {
			return nil, fmt.Errorf("scan listening time group: %w", err)
		}
		groups = append(groups, group)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read listening time groups: %w", err)
	}
	return groups, nil
}

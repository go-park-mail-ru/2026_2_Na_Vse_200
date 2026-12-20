package postgres_test

import (
	"errors"
	"sync"
	"testing"
	"time"
	"uuid"

	"2026_2_Na_Vse_200/internal/repository/postgres"
	"2026_2_Na_Vse_200/pkg/models"
	"github.com/jackc/pgx/v5/pgxpool"
)

func listeningTrack(t *testing.T, pool *pgxpool.Pool, owner models.UserID, status string) models.TrackID {
	t.Helper()
	var id string
	query := `WITH audio AS (
		INSERT INTO media_file (storage_key, mime_type, byte_size, duration_ms)
		VALUES ($1, 'audio/mpeg', 100, 180000) RETURNING id
	)
	INSERT INTO track (uploader_id, title, audio_file_id, status)
	SELECT $2::uuid, 'Listening test', id, $3 FROM audio RETURNING id::text`
	if err := pool.QueryRow(t.Context(), query, "audio/"+uuid.New().String(), string(owner), status).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return models.TrackID(id)
}

func TestListeningRepository(t *testing.T) {
	pool, _ := sessionTestDatabase(t)
	ctx := t.Context()
	owner := sessionTestUser(t, pool)
	other := sessionTestUser(t, pool)
	first := listeningTrack(t, pool, owner.ID, "published")
	second := listeningTrack(t, pool, owner.ID, "published")
	draft := listeningTrack(t, pool, owner.ID, "draft")
	artistA, artistB := uuid.New().String(), uuid.New().String()
	if _, err := pool.Exec(ctx, `INSERT INTO artist (id,name) VALUES ($1,'Artist A'),($2,'Artist B')`, artistA, artistB); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO track_artist (track_id,artist_id) VALUES ($1,$3),($1,$4),($2,$3)`, first, second, artistA, artistB); err != nil {
		t.Fatal(err)
	}
	from := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	to := from.Add(30 * 24 * time.Hour)
	start := time.Date(2026, 12, 7, 22, 30, 0, 0, time.UTC)
	repo := postgres.NewListeningRepo(pool)
	makeEvent := func(user models.UserID, track models.TrackID, when time.Time) models.ListeningEvent {
		return models.ListeningEvent{ID: models.ListeningEventID(uuid.New().String()), AccountID: user,
			TrackID: track, StartedAt: when, ListenedMS: 30000}
	}
	record := func(event models.ListeningEvent) {
		t.Helper()
		if err := repo.Record(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	event := makeEvent(owner.ID, first, start)
	record(event)
	var parallel sync.WaitGroup
	for _, duration := range []int64{45000, 30000, 90000, 60000, 35000} {
		parallel.Go(func() {
			update := event
			update.ListenedMS = duration
			if err := repo.Record(ctx, update); err != nil {
				t.Errorf("record %d: %v", duration, err)
			}
		})
	}
	parallel.Wait()
	for _, changed := range []models.ListeningEvent{
		{ID: event.ID, AccountID: other.ID, TrackID: first, StartedAt: start, ListenedMS: 120000},
		{ID: event.ID, AccountID: owner.ID, TrackID: second, StartedAt: start, ListenedMS: 120000},
		{ID: event.ID, AccountID: owner.ID, TrackID: first, StartedAt: start.Add(time.Minute), ListenedMS: 120000},
	} {
		if err := repo.Record(ctx, changed); !errors.Is(err, models.ErrListeningConflict) {
			t.Fatalf("conflicting event: %v", err)
		}
	}
	if err := repo.Record(ctx, makeEvent(owner.ID, draft, start)); !errors.Is(err, models.ErrTrackNotFound) {
		t.Fatalf("draft track: %v", err)
	}
	record(makeEvent(owner.ID, first, start.Add(time.Hour)))
	record(makeEvent(owner.ID, second, from))
	record(makeEvent(owner.ID, first, from.Add(-time.Second)))
	record(makeEvent(owner.ID, first, to))
	record(makeEvent(other.ID, second, start))
	if _, err := pool.Exec(ctx, `INSERT INTO listening_event (id,account_id,track_id,started_at) VALUES ($1,$2,$3,$4)`, uuid.New().String(), owner.ID, second, start); err != nil {
		t.Fatal(err)
	}
	stats, err := repo.Stats(ctx, owner.ID, from, to, "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	if stats.PlayCount != 3 || stats.ListeningMS != 150000 || stats.UniqueTracks != 2 || stats.UniqueArtists != 2 {
		t.Fatalf("summary: %+v", stats)
	}
	if len(stats.TopTracks) != 2 || stats.TopTracks[0].Track.ID != first || stats.TopTracks[0].PlayCount != 2 ||
		len(stats.TopTracks[0].Track.Artists) != 2 || stats.TopTracks[1].Track.ID != second || stats.TopTracks[1].Track.DurationMS != 180000 {
		t.Fatalf("top tracks: %+v", stats.TopTracks)
	}
	if len(stats.TopArtists) != 2 || string(stats.TopArtists[0].Artist.ID) != artistA || stats.TopArtists[0].PlayCount != 3 || stats.TopArtists[1].PlayCount != 2 {
		t.Fatalf("top artists: %+v", stats.TopArtists)
	}
	var nightMS int64
	for _, group := range stats.TimeGroups {
		if group.Weekday == 2 && group.Hour < 6 {
			nightMS += group.ListeningMS
		}
	}
	if nightMS != 120000 {
		t.Fatalf("time zone groups: %+v", stats.TimeGroups)
	}
	otherStats, err := repo.Stats(ctx, other.ID, from, to, "UTC")
	if err != nil || otherStats.PlayCount != 1 || otherStats.ListeningMS != 30000 {
		t.Fatalf("other user: %+v, %v", otherStats, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE track SET status = 'unpublished' WHERE id = $1`, first); err != nil {
		t.Fatal(err)
	}
	stats, err = repo.Stats(ctx, owner.ID, from, to, "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	if stats.PlayCount != 1 || stats.ListeningMS != 30000 || stats.UniqueTracks != 1 || stats.UniqueArtists != 1 {
		t.Fatalf("summary after unpublishing: %+v", stats)
	}
	if len(stats.TopTracks) != 1 || stats.TopTracks[0].Track.ID != second || stats.TopTracks[0].PlayCount != 1 {
		t.Fatalf("top tracks after unpublishing: %+v", stats.TopTracks)
	}
	if len(stats.TopArtists) != 1 || string(stats.TopArtists[0].Artist.ID) != artistA || stats.TopArtists[0].PlayCount != 1 {
		t.Fatalf("top artists after unpublishing: %+v", stats.TopArtists)
	}
	if len(stats.TimeGroups) != 1 || stats.TimeGroups[0].ListeningMS != 30000 {
		t.Fatalf("time groups after unpublishing: %+v", stats.TimeGroups)
	}
	if err := postgres.NewUserRepo(pool).DeleteAccount(ctx, owner.ID, owner.PasswordHash); err != nil {
		t.Fatal(err)
	}
	empty, err := repo.Stats(ctx, owner.ID, from, to, "UTC")
	if err != nil || empty.PlayCount != 0 || empty.ListeningMS != 0 || len(empty.TopTracks) != 0 {
		t.Fatalf("deleted account history: %+v, %v", empty, err)
	}
}

func TestListeningMigrationPreservesEvents(t *testing.T) {
	const migration = "000018_listening_event_duration.up.sql"
	pool, _ := sessionTestDatabaseBefore(t, migration)
	owner := sessionTestUser(t, pool).ID
	track := listeningTrack(t, pool, owner, "published")
	id := uuid.New().String()
	if _, err := pool.Exec(t.Context(), `INSERT INTO listening_event (id,account_id,track_id) VALUES ($1,$2,$3)`, id, owner, track); err != nil {
		t.Fatal(err)
	}
	applySessionTestMigration(t, t.Context(), pool, migration)
	var duration int64
	if err := pool.QueryRow(t.Context(), `SELECT listened_ms FROM listening_event WHERE id=$1`, id).Scan(&duration); err != nil || duration != 0 {
		t.Fatalf("legacy duration: %d, %v", duration, err)
	}
}

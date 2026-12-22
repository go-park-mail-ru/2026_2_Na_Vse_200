package postgres

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"2026_2_Na_Vse_200/pkg/models"
	"github.com/DATA-DOG/go-sqlmock"
)

func TestListeningRecordResult(t *testing.T) {
	failure := errors.New("database unavailable")
	event := models.ListeningEvent{
		ID: "event", AccountID: "listener", TrackID: "track",
		StartedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), ListenedMS: 42000,
	}
	tests := []struct {
		name             string
		published, saved bool
		dbError, want    error
	}{
		{name: "recorded", published: true, saved: true},
		{name: "unpublished track", want: models.ErrTrackNotFound},
		{name: "conflicting event", published: true, want: models.ErrListeningConflict},
		{name: "query failure", dbError: failure, want: failure},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, mock := newMockPool(t)
			query := mock.ExpectQuery("INSERT INTO listening_event").
				WithArgs("event", "listener", "track", event.StartedAt, event.ListenedMS)
			if tt.dbError != nil {
				query.WillReturnError(tt.dbError)
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"published", "saved"}).AddRow(tt.published, tt.saved))
			}
			if err := (&ListeningRepo{pool: pool}).Record(t.Context(), event); !errors.Is(err, tt.want) {
				t.Fatalf("Record error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestListeningStatsCombinesRows(t *testing.T) {
	pool, mock := newMockPool(t)
	from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(7 * 24 * time.Hour)
	mock.ExpectBegin()
	mock.ExpectQuery("COALESCE\\(SUM\\(listened_ms\\)").WithArgs("listener", from, to).
		WillReturnRows(sqlmock.NewRows([]string{"ms", "plays", "tracks", "artists"}).AddRow(115000, 3, 2, 2))
	mock.ExpectQuery("FROM ranked JOIN track").WithArgs("listener", from, to).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "duration", "cover", "artist", "name", "plays"}).
			AddRow("track-1", "Duet", 180000, "cover-1", "artist-1", "Ada", 2).
			AddRow("track-1", "Duet", 180000, "cover-1", "artist-2", "Lin", 2).
			AddRow("track-2", "Instrumental", 60000, nil, nil, nil, 1))
	mock.ExpectQuery("FROM ranked JOIN artist").WithArgs("listener", from, to).
		WillReturnRows(sqlmock.NewRows([]string{"id", "name", "image", "plays"}).
			AddRow("artist-1", "Ada", "portrait", 2))
	mock.ExpectQuery("EXTRACT\\(ISODOW").WithArgs("listener", from, to, "Europe/Moscow").
		WillReturnRows(sqlmock.NewRows([]string{"weekday", "hour", "ms"}).AddRow(2, 19, 115000))
	mock.ExpectCommit()

	got, err := (&ListeningRepo{pool: pool}).Stats(t.Context(), "listener", from, to, "Europe/Moscow")
	cover, portrait := models.MediaFileID("cover-1"), models.MediaFileID("portrait")
	want := models.ListeningStats{
		ListeningMS: 115000, PlayCount: 3, UniqueTracks: 2, UniqueArtists: 2,
		TopTracks: []models.ListeningTrack{
			{Track: models.Track{ID: "track-1", Title: "Duet", DurationMS: 180000, CoverFileID: &cover,
				Artists: []models.ArtistRef{{ID: "artist-1", Name: "Ada"}, {ID: "artist-2", Name: "Lin"}}}, PlayCount: 2},
			{Track: models.Track{ID: "track-2", Title: "Instrumental", DurationMS: 60000, Artists: []models.ArtistRef{}}, PlayCount: 1},
		},
		TopArtists: []models.ListeningArtist{{Artist: models.Artist{ID: "artist-1", Name: "Ada", ImageFileID: &portrait}, PlayCount: 2}},
		TimeGroups: []models.ListeningTimeGroup{{Weekday: 2, Hour: 19, ListeningMS: 115000}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Stats = %+v, %v; want %+v", got, err, want)
	}
}

func TestListeningStatsRollsBackOnQueryFailure(t *testing.T) {
	failure := errors.New("query interrupted")
	for _, failed := range []int{0, 1, 2, 3} {
		names := []string{"summary", "tracks", "artists", "time groups"}
		t.Run(names[failed], func(t *testing.T) {
			pool, mock := newMockPool(t)
			mock.ExpectBegin()
			queries := []struct {
				pattern string
				rows    *sqlmock.Rows
			}{
				{"COALESCE\\(SUM\\(listened_ms\\)", sqlmock.NewRows([]string{"ms", "plays", "tracks", "artists"}).AddRow(0, 0, 0, 0)},
				{"FROM ranked JOIN track", sqlmock.NewRows([]string{"id", "title", "duration", "cover", "artist", "name", "plays"})},
				{"FROM ranked JOIN artist", sqlmock.NewRows([]string{"id", "name", "image", "plays"})},
				{"EXTRACT\\(ISODOW", nil},
			}
			for i, query := range queries[:failed+1] {
				expected := mock.ExpectQuery(query.pattern)
				if i == failed {
					expected.WillReturnError(failure)
				} else {
					expected.WillReturnRows(query.rows)
				}
			}
			mock.ExpectRollback()
			_, err := (&ListeningRepo{pool: pool}).Stats(t.Context(), "listener", time.Time{}, time.Time{}, "UTC")
			if !errors.Is(err, failure) {
				t.Fatalf("Stats error = %v, want %v", err, failure)
			}
		})
	}
}

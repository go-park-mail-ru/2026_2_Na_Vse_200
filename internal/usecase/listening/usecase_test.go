package listening

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"2026_2_Na_Vse_200/pkg/models"
)

type testRepo struct {
	record func(models.ListeningEvent) error
	stats  func(models.UserID, time.Time, time.Time, string) (models.ListeningStats, error)
}

func (r testRepo) Record(_ context.Context, event models.ListeningEvent) error {
	return r.record(event)
}

func (r testRepo) Stats(_ context.Context, userID models.UserID, from, to time.Time, timezone string) (models.ListeningStats, error) {
	return r.stats(userID, from, to, timezone)
}

func TestRecordValidation(t *testing.T) {
	now := time.Date(2026, 12, 18, 19, 0, 0, 0, time.UTC)
	owner := models.UserID(uuid.New().String())
	event := models.ListeningEvent{
		ID: models.ListeningEventID(uuid.New().String()), TrackID: models.TrackID(uuid.New().String()),
		AccountID: "untrusted", StartedAt: now.Add(-time.Minute), ListenedMS: 30000,
	}
	var calls int
	u := New(testRepo{record: func(got models.ListeningEvent) error {
		calls++
		if got.AccountID != owner || got.ID != event.ID || got.ListenedMS != event.ListenedMS {
			t.Fatalf("recorded event: %+v", got)
		}
		return models.ErrListeningConflict
	}})
	u.now = func() time.Time { return now }
	if err := u.Record(t.Context(), owner, event); !errors.Is(err, models.ErrListeningConflict) {
		t.Fatalf("record error = %v", err)
	}
	for _, tc := range []struct {
		field string
		edit  func(*models.ListeningEvent)
	}{
		{"playback_id", func(e *models.ListeningEvent) { e.ID = "bad" }},
		{"track_id", func(e *models.ListeningEvent) { e.TrackID = "bad" }},
		{"started_at", func(e *models.ListeningEvent) { e.StartedAt = time.Time{} }},
		{"started_at", func(e *models.ListeningEvent) { e.StartedAt = now.Add(2 * time.Minute) }},
		{"listened_ms", func(e *models.ListeningEvent) { e.ListenedMS = 29999 }},
		{"listened_ms", func(e *models.ListeningEvent) { e.ListenedMS = 180000 }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			invalid := event
			tc.edit(&invalid)
			var validation *models.ValidationError
			if err := u.Record(t.Context(), owner, invalid); !errors.As(err, &validation) || validation.Fields[tc.field] == "" {
				t.Fatalf("validation error = %v, fields = %+v", err, validation)
			}
		})
	}
	if calls != 1 {
		t.Fatalf("repository calls = %d", calls)
	}
}

func TestProfilePeriodAndGroups(t *testing.T) {
	now := time.Date(2026, 12, 18, 19, 0, 0, 0, time.UTC)
	owner := models.UserID(uuid.New().String())
	var calls int
	u := New(testRepo{stats: func(got models.UserID, from, to time.Time, timezone string) (models.ListeningStats, error) {
		calls++
		if got != owner || !from.Equal(now.Add(-30*24*time.Hour)) || !to.Equal(now) || timezone != "Europe/Moscow" {
			t.Fatalf("unexpected query: %s %s %s %s", got, from, to, timezone)
		}
		return models.ListeningStats{
			ListeningMS: 90000, PlayCount: 3, UniqueTracks: 2, UniqueArtists: 1,
			TimeGroups: []models.ListeningTimeGroup{
				{Weekday: 1, Hour: 6, ListeningMS: 30000},
				{Weekday: 1, Hour: 12, ListeningMS: 30000},
				{Weekday: 7, Hour: 0, ListeningMS: 30000},
			},
		}, nil
	}})
	u.now = func() time.Time { return now }
	profile, err := u.Profile(t.Context(), owner, "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	if profile.PeriodDays != 30 || profile.ListenerType != nil || len(profile.ByWeekday) != 7 || len(profile.ByTimeOfDay) != 4 {
		t.Fatalf("profile: %+v", profile)
	}
	if profile.ByWeekday[0].ListeningMS != 60000 || profile.ByWeekday[6].ListeningMS != 30000 || profile.ByWeekday[2].ListeningMS != 0 {
		t.Fatalf("weekdays: %+v", profile.ByWeekday)
	}
	want := []int{33, 34, 0, 33}
	for i, period := range profile.ByTimeOfDay {
		if period.Percent != want[i] {
			t.Fatalf("period %s = %d, want %d", period.Period, period.Percent, want[i])
		}
	}
	for _, timezone := range []string{"Invalid/Zone", "Local"} {
		var validation *models.ValidationError
		if _, err := u.Profile(t.Context(), owner, timezone); !errors.As(err, &validation) {
			t.Fatalf("invalid timezone %q: %v", timezone, err)
		}
	}
	if calls != 1 {
		t.Fatalf("repository calls = %d", calls)
	}
}

func TestClassify(t *testing.T) {
	for _, tc := range []struct {
		name          string
		plays         int64
		listeningMS   int64
		trackPlays    int64
		artistPlays   int64
		uniqueTracks  int64
		uniqueArtists int64
		times         [4]int64
		weekend       int64
		want          string
	}{
		{name: "not enough data", plays: 9, want: ""},
		{name: "night priority", plays: 20, listeningMS: 100, trackPlays: 10, artistPlays: 20, times: [4]int64{0, 50, 0, 50}, want: "night_listener"},
		{name: "repeat priority", plays: 20, listeningMS: 100, trackPlays: 7, artistPlays: 10, times: [4]int64{51, 0, 0, 49}, want: "repeat_listener"},
		{name: "fan below repeat threshold", plays: 20, listeningMS: 100, trackPlays: 6, artistPlays: 10, want: "loyal_fan"},
		{name: "marathon", plays: 300, listeningMS: (20 * time.Hour).Milliseconds(), trackPlays: 20, artistPlays: 40, want: "marathon_listener"},
		{name: "morning", plays: 20, listeningMS: 100, times: [4]int64{50, 40, 10, 0}, want: "morning_listener"},
		{name: "evening", plays: 20, listeningMS: 100, times: [4]int64{10, 40, 50, 0}, want: "evening_listener"},
		{name: "weekend", plays: 20, listeningMS: 100, times: [4]int64{20, 40, 30, 10}, weekend: 60, want: "weekend_listener"},
		{name: "explorer", plays: 20, listeningMS: 100, uniqueTracks: 12, uniqueArtists: 3, weekend: 59, want: "explorer"},
		{name: "balanced", plays: 20, listeningMS: 100, uniqueTracks: 11, uniqueArtists: 3, want: "balanced_listener"},
		{name: "too few artists", plays: 20, listeningMS: 100, uniqueTracks: 15, uniqueArtists: 2, want: "balanced_listener"},
		{name: "zero time", plays: 10, want: "balanced_listener"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stats := models.ListeningStats{PlayCount: tc.plays, ListeningMS: tc.listeningMS,
				UniqueTracks: tc.uniqueTracks, UniqueArtists: tc.uniqueArtists,
				TopTracks:  []models.ListeningTrack{{PlayCount: tc.trackPlays}},
				TopArtists: []models.ListeningArtist{{PlayCount: tc.artistPlays}},
			}
			got := classify(stats, tc.times, tc.weekend)
			if tc.want == "" {
				if got != nil {
					t.Fatalf("got %+v", got)
				}
			} else if got == nil || got.Code != tc.want {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestProfileWeekendListener(t *testing.T) {
	profile := newProfile(models.ListeningStats{
		PlayCount: 10, ListeningMS: 300000,
		TimeGroups: []models.ListeningTimeGroup{
			{Weekday: 6, Hour: 13, ListeningMS: 90000},
			{Weekday: 7, Hour: 19, ListeningMS: 90000},
			{Weekday: 1, Hour: 8, ListeningMS: 120000},
		},
	})
	if profile.ListenerType == nil || profile.ListenerType.Code != "weekend_listener" {
		t.Fatalf("listener type = %+v", profile.ListenerType)
	}
}

func TestEmptyProfile(t *testing.T) {
	profile := newProfile(models.ListeningStats{})
	if profile.ListenerType != nil || profile.PlayCount != 0 || len(profile.ByWeekday) != 7 || len(profile.ByTimeOfDay) != 4 {
		t.Fatalf("empty profile: %+v", profile)
	}
	for _, day := range profile.ByWeekday {
		if day.ListeningMS != 0 {
			t.Fatal(day)
		}
	}
	for _, period := range profile.ByTimeOfDay {
		if period.Percent != 0 {
			t.Fatal(period)
		}
	}
}

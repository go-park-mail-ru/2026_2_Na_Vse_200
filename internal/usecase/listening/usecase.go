package listening

import (
	"context"
	"fmt"
	"math"
	"time"
	_ "time/tzdata"
	"uuid"

	"2026_2_Na_Vse_200/pkg/models"
)

const (
	periodDays      = 30
	minListenedMS   = 30000
	clockTolerance  = time.Minute
	minProfilePlays = 10
)

type Repository interface {
	Record(context.Context, models.ListeningEvent) error
	Stats(context.Context, models.UserID, time.Time, time.Time, string) (models.ListeningStats, error)
}

type Usecase struct {
	repo Repository
	now  func() time.Time
}

func New(repo Repository) *Usecase {
	return &Usecase{repo: repo, now: time.Now}
}

type ListenerType struct {
	Code        string
	Title       string
	Description string
}

type WeekdayStats struct {
	Weekday     int
	ListeningMS int64
}

type TimeOfDayStats struct {
	Period  string
	Percent int
}

type Profile struct {
	PeriodDays    int
	ListeningMS   int64
	PlayCount     int64
	UniqueTracks  int64
	UniqueArtists int64
	ListenerType  *ListenerType
	TopTracks     []models.ListeningTrack
	TopArtists    []models.ListeningArtist
	ByWeekday     []WeekdayStats
	ByTimeOfDay   []TimeOfDayStats
}

func (u *Usecase) Record(ctx context.Context, userID models.UserID, event models.ListeningEvent) error {
	fields := make(map[string]string)
	playbackID, err := uuid.Parse(string(event.ID))
	if err != nil {
		fields["playback_id"] = "Некорректный ID воспроизведения"
	}
	trackID, err := uuid.Parse(string(event.TrackID))
	if err != nil {
		fields["track_id"] = "Некорректный ID трека"
	}
	now := u.now()
	if event.StartedAt.IsZero() || event.StartedAt.After(now.Add(clockTolerance)) {
		fields["started_at"] = "Некорректное время начала воспроизведения"
	}
	if event.ListenedMS < minListenedMS || event.ListenedMS > now.Add(clockTolerance).Sub(event.StartedAt).Milliseconds() {
		fields["listened_ms"] = "Некорректная продолжительность прослушивания"
	}
	if len(fields) != 0 {
		return &models.ValidationError{Fields: fields}
	}
	event.ID = models.ListeningEventID(playbackID.String())
	event.TrackID = models.TrackID(trackID.String())
	event.AccountID = userID
	if err := u.repo.Record(ctx, event); err != nil {
		return fmt.Errorf("record listening: %w", err)
	}
	return nil
}

func (u *Usecase) Profile(ctx context.Context, userID models.UserID, timezone string) (Profile, error) {
	if timezone == "" {
		timezone = "UTC"
	}
	if _, err := time.LoadLocation(timezone); err != nil || timezone == "Local" {
		return Profile{}, &models.ValidationError{Fields: map[string]string{"timezone": "Некорректный часовой пояс"}}
	}
	to := u.now().UTC()
	from := to.Add(-periodDays * 24 * time.Hour)
	stats, err := u.repo.Stats(ctx, userID, from, to, timezone)
	if err != nil {
		return Profile{}, fmt.Errorf("get listening profile: %w", err)
	}
	return newProfile(stats), nil
}

func newProfile(stats models.ListeningStats) Profile {
	profile := Profile{
		PeriodDays: periodDays, ListeningMS: stats.ListeningMS, PlayCount: stats.PlayCount,
		UniqueTracks: stats.UniqueTracks, UniqueArtists: stats.UniqueArtists,
		TopTracks: stats.TopTracks, TopArtists: stats.TopArtists,
		ByWeekday:   make([]WeekdayStats, 7),
		ByTimeOfDay: []TimeOfDayStats{{Period: "morning"}, {Period: "day"}, {Period: "evening"}, {Period: "night"}},
	}
	for i := range profile.ByWeekday {
		profile.ByWeekday[i].Weekday = i + 1
	}
	var times [4]int64
	for _, group := range stats.TimeGroups {
		profile.ByWeekday[group.Weekday-1].ListeningMS += group.ListeningMS
		// Интервалы в порядке полей ByTimeOfDay, начиная с 06:00.
		period := ((group.Hour + 18) % 24) / 6
		times[period] += group.ListeningMS
	}
	if stats.ListeningMS > 0 {
		var cumulative int64
		var previous int
		for i, milliseconds := range times {
			cumulative += milliseconds
			rounded := int(math.Round(100 * float64(cumulative) / float64(stats.ListeningMS)))
			profile.ByTimeOfDay[i].Percent = rounded - previous
			previous = rounded
		}
	}
	weekendMS := profile.ByWeekday[5].ListeningMS + profile.ByWeekday[6].ListeningMS
	profile.ListenerType = classify(stats, times, weekendMS)
	return profile
}

func classify(stats models.ListeningStats, times [4]int64, weekendMS int64) *ListenerType {
	if stats.PlayCount < minProfilePlays {
		return nil
	}
	switch {
	case hasShare(times[3], stats.ListeningMS, 0.5):
		return &ListenerType{Code: "night_listener", Title: "Ночной слушатель", Description: "Большая часть твоей музыки звучит ночью."}
	case len(stats.TopTracks) > 0 && hasShare(stats.TopTracks[0].PlayCount, stats.PlayCount, 0.35):
		return &ListenerType{Code: "repeat_listener", Title: "На повторе", Description: "У тебя есть трек, который ты включаешь снова и снова."}
	case len(stats.TopArtists) > 0 && hasShare(stats.TopArtists[0].PlayCount, stats.PlayCount, 0.5):
		return &ListenerType{Code: "loyal_fan", Title: "Преданный фанат", Description: "Один исполнитель занимает особое место в твоих прослушиваниях."}
	case stats.ListeningMS >= (20 * time.Hour).Milliseconds():
		return &ListenerType{Code: "marathon_listener", Title: "Музыкальный марафонец", Description: "За месяц ты провёл с музыкой уже не меньше 20 часов. У твоих дней свой саундтрек."}
	case hasShare(times[0], stats.ListeningMS, 0.5):
		return &ListenerType{Code: "morning_listener", Title: "Ранняя пташка", Description: "Половина твоего музыкального времени или больше приходится на утро. Ты любишь начинать день под музыку."}
	case hasShare(times[2], stats.ListeningMS, 0.5):
		return &ListenerType{Code: "evening_listener", Title: "Ловец закатов", Description: "Вечер — твоё любимое время для музыки. Именно тогда ты слушаешь больше всего."}
	case hasShare(weekendMS, stats.ListeningMS, 0.6):
		return &ListenerType{Code: "weekend_listener", Title: "Звезда выходных", Description: "По выходным ты слушаешь музыку особенно активно."}
	case stats.UniqueArtists >= 3 && hasShare(stats.UniqueTracks, stats.PlayCount, 0.6):
		return &ListenerType{Code: "explorer", Title: "Музыкальный исследователь", Description: "Ты постоянно открываешь для себя разные треки и исполнителей."}
	default:
		return &ListenerType{Code: "balanced_listener", Title: "В своём ритме", Description: "Ты возвращаешься к знакомым трекам, меняешь исполнителей и слушаешь музыку по своему расписанию."}
	}
}

func hasShare(value, total int64, threshold float64) bool {
	return total > 0 && float64(value)/float64(total) >= threshold
}

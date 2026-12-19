package listening

import (
	"time"

	"2026_2_Na_Vse_200/internal/delivery/handlers/home"
	listeningusecase "2026_2_Na_Vse_200/internal/usecase/listening"
)

//go:generate go run github.com/mailru/easyjson/easyjson -pkg -disallow_unknown_fields -output_filename listening_easyjson.go .

//easyjson:json
type eventRequest struct {
	PlaybackID string    `json:"playback_id"`
	TrackID    string    `json:"track_id"`
	StartedAt  time.Time `json:"started_at"`
	ListenedMS int64     `json:"listened_ms"`
}

//easyjson:json
type profileResponse struct {
	PeriodDays    int                 `json:"period_days"`
	ListeningMS   int64               `json:"listening_ms"`
	PlayCount     int64               `json:"play_count"`
	UniqueTracks  int64               `json:"unique_tracks"`
	UniqueArtists int64               `json:"unique_artists"`
	ListenerType  *listenerType       `json:"listener_type"`
	TopTracks     []topTrack          `json:"top_tracks"`
	TopArtists    []topArtist         `json:"top_artists"`
	ByWeekday     []weekdayResponse   `json:"by_weekday"`
	ByTimeOfDay   []timeOfDayResponse `json:"by_time_of_day"`
}

type listenerType struct {
	Code        string `json:"code"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type topTrack struct {
	Track     home.TrackResponse `json:"track"`
	PlayCount int64              `json:"play_count"`
}

type topArtist struct {
	Artist    home.ArtistResponse `json:"artist"`
	PlayCount int64               `json:"play_count"`
}

type weekdayResponse struct {
	Weekday     int   `json:"weekday"`
	ListeningMS int64 `json:"listening_ms"`
}

type timeOfDayResponse struct {
	Period  string `json:"period"`
	Percent int    `json:"percent"`
}

func newProfileResponse(profile listeningusecase.Profile) profileResponse {
	out := profileResponse{
		PeriodDays: profile.PeriodDays, ListeningMS: profile.ListeningMS, PlayCount: profile.PlayCount,
		UniqueTracks: profile.UniqueTracks, UniqueArtists: profile.UniqueArtists,
		TopTracks:   make([]topTrack, 0, len(profile.TopTracks)),
		TopArtists:  make([]topArtist, 0, len(profile.TopArtists)),
		ByWeekday:   make([]weekdayResponse, 0, len(profile.ByWeekday)),
		ByTimeOfDay: make([]timeOfDayResponse, 0, len(profile.ByTimeOfDay)),
	}
	if profile.ListenerType != nil {
		out.ListenerType = &listenerType{
			Code: profile.ListenerType.Code, Title: profile.ListenerType.Title, Description: profile.ListenerType.Description,
		}
	}
	for _, item := range profile.TopTracks {
		out.TopTracks = append(out.TopTracks, topTrack{Track: home.NewTrackResponse(item.Track), PlayCount: item.PlayCount})
	}
	for _, item := range profile.TopArtists {
		out.TopArtists = append(out.TopArtists, topArtist{Artist: home.NewArtistResponse(item.Artist), PlayCount: item.PlayCount})
	}
	for _, day := range profile.ByWeekday {
		out.ByWeekday = append(out.ByWeekday, weekdayResponse{Weekday: day.Weekday, ListeningMS: day.ListeningMS})
	}
	for _, period := range profile.ByTimeOfDay {
		out.ByTimeOfDay = append(out.ByTimeOfDay, timeOfDayResponse{Period: period.Period, Percent: period.Percent})
	}
	return out
}

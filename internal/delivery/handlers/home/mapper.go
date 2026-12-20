package home

import (
	"time"

	"2026_2_Na_Vse_200/pkg/mediaurl"
	"2026_2_Na_Vse_200/pkg/models"
)

func NewTrackResponses(tracks []models.Track) []TrackResponse {
	out := make([]TrackResponse, 0, len(tracks))
	for _, track := range tracks {
		out = append(out, NewTrackResponse(track))
	}
	return out
}

func NewTrackResponse(track models.Track) TrackResponse {
	return TrackResponse{
		ID:         string(track.ID),
		Title:      track.Title,
		DurationMS: track.DurationMS,
		CoverURL:   mediaurl.OptionalPath(track.CoverFileID),
		Artists:    newArtistRefResponses(track.Artists),
	}
}

func NewArtistResponses(artists []models.Artist) []ArtistResponse {
	out := make([]ArtistResponse, 0, len(artists))
	for _, artist := range artists {
		out = append(out, NewArtistResponse(artist))
	}
	return out
}

func NewArtistResponse(artist models.Artist) ArtistResponse {
	return ArtistResponse{
		ID:       string(artist.ID),
		Name:     artist.Name,
		ImageURL: mediaurl.OptionalPath(artist.ImageFileID),
	}
}

func NewAlbumResponses(albums []models.Album) []AlbumResponse {
	out := make([]AlbumResponse, 0, len(albums))
	for _, album := range albums {
		out = append(out, NewAlbumResponse(album))
	}
	return out
}

func NewAlbumResponse(album models.Album) AlbumResponse {
	return AlbumResponse{
		ID:          string(album.ID),
		Title:       album.Title,
		ReleaseDate: formatReleaseDate(album.ReleaseDate),
		CoverURL:    mediaurl.OptionalPath(album.CoverFileID),
		Artists:     newArtistRefResponses(album.Artists),
	}
}

func newArtistRefResponses(artists []models.ArtistRef) []ArtistRefResponse {
	out := make([]ArtistRefResponse, 0, len(artists))
	for _, artist := range artists {
		out = append(out, ArtistRefResponse{
			ID:   string(artist.ID),
			Name: artist.Name,
		})
	}
	return out
}

func formatReleaseDate(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.UTC().Format("2006-01-02")
	return &formatted
}

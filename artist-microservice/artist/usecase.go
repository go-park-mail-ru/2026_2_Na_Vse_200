package artist

import (
	"context"
	"errors"
	"fmt"

	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/events"
	"2026_2_Na_Vse_200/pkg/validation"
)

const pageLimit = 50

var ErrInvalidPagination = errors.New("invalid pagination")

type ArtistPage = models.ArtistPage

type ArtistRepository interface {
	GetByID(ctx context.Context, id models.ArtistID) (models.Artist, error)
	Tracks(ctx context.Context, id models.ArtistID, limit, offset int) ([]models.Track, error)
	Albums(ctx context.Context, id models.ArtistID, limit, offset int) ([]models.Album, error)
}

type ArtistUsecase struct {
	events  events.EventSink
	artists ArtistRepository
}

func NewArtistUsecase(artists ArtistRepository) *ArtistUsecase {
	return &ArtistUsecase{artists: artists}
}

// WithEvents configures diagnostics during service assembly.
func (u *ArtistUsecase) WithEvents(sink events.EventSink) *ArtistUsecase {
	u.events = sink
	return u
}

func (u *ArtistUsecase) Page(ctx context.Context, id models.ArtistID) (ArtistPage, error) {
	return u.PageAt(ctx, id, pageLimit, 0)
}

func (u *ArtistUsecase) PageAt(ctx context.Context, id models.ArtistID, limit, offset int) (ArtistPage, error) {
	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "artists.page"})
	if !validation.ValidPagination(limit, offset) {
		return ArtistPage{}, ErrInvalidPagination
	}

	artist, err := u.artists.GetByID(ctx, id)
	if err != nil {
		u.events.Record(ctx, "artist.Page: чтение исполнителя", err, map[string]any{"artist_id": string(id)})
		return ArtistPage{}, fmt.Errorf("read artist: %w", err)
	}
	u.events.Record(ctx, "artist.Page: исполнитель получен", nil, map[string]any{"artist_id": string(artist.ID)})

	tracks, err := u.artists.Tracks(ctx, id, limit, offset)
	if err != nil {
		u.events.Record(ctx, "artist.Page: чтение треков", err, map[string]any{"artist_id": string(id)})
		return ArtistPage{}, fmt.Errorf("read artist tracks: %w", err)
	}
	u.events.Record(ctx, "artist.Page: треки получены", nil, map[string]any{"artist_id": string(id), "count": len(tracks)})

	albums, err := u.artists.Albums(ctx, id, limit, offset)
	if err != nil {
		u.events.Record(ctx, "artist.Page: чтение альбомов", err, map[string]any{"artist_id": string(id)})
		return ArtistPage{}, fmt.Errorf("read artist albums: %w", err)
	}
	u.events.Record(ctx, "artist.Page: альбомы получены", nil, map[string]any{"artist_id": string(id), "count": len(albums)})

	return ArtistPage{Artist: artist, Tracks: tracks, Albums: albums}, nil
}

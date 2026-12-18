package catalog

import (
	"context"
	"fmt"

	"2026_2_Na_Vse_200/pkg/events"

	"2026_2_Na_Vse_200/internal/usecase/ports"
	"2026_2_Na_Vse_200/pkg/models"
)

const homeLimit = 20

type Home struct {
	Tracks  []models.Track
	Artists []models.Artist
	Albums  []models.Album
}

type Usecase struct {
	events  events.EventSink
	catalog ports.CatalogRepository
}

func New(catalog ports.CatalogRepository) *Usecase {
	return &Usecase{catalog: catalog}
}

func (u *Usecase) Home(ctx context.Context) (Home, error) {

	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "catalog.home"})

	tracks, err := u.catalog.HomeTracks(ctx, homeLimit)
	if err != nil {
		u.events.Record(ctx, "catalog.Home: чтение треков", err, nil)
		return Home{}, fmt.Errorf("home tracks: %w", err)
	}
	u.events.Record(ctx, "catalog.Home: треки получены", nil, map[string]any{"count": len(tracks)})

	artists, err := u.catalog.HomeArtists(ctx, homeLimit)
	if err != nil {
		u.events.Record(ctx, "catalog.Home: чтение исполнителей", err, nil)
		return Home{}, fmt.Errorf("home artists: %w", err)
	}
	u.events.Record(ctx, "catalog.Home: исполнители получены", nil, map[string]any{"count": len(artists)})

	albums, err := u.catalog.HomeAlbums(ctx, homeLimit)
	if err != nil {
		u.events.Record(ctx, "catalog.Home: чтение альбомов", err, nil)
		return Home{}, fmt.Errorf("home albums: %w", err)
	}
	u.events.Record(ctx, "catalog.Home: альбомы получены", nil, map[string]any{"count": len(albums)})

	return Home{Tracks: tracks, Artists: artists, Albums: albums}, nil
}

// WithEvents binds diagnostics at the composition root.
func (u *Usecase) WithEvents(sink events.EventSink) *Usecase {
	u.events = sink
	return u
}

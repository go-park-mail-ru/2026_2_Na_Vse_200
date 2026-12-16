package catalog

import (
	"context"
	"strings"

	"2026_2_Na_Vse_200/pkg/models"
)

type Albums interface {
	Album(context.Context, models.AlbumID) (models.AlbumPage, error)
}

type Tracks interface {
	GetAudio(context.Context, models.TrackID) (models.MediaFile, error)
	FavoriteTracks(context.Context, models.UserID) ([]models.Track, error)
	SetFavorite(context.Context, models.UserID, models.TrackID, bool) error
}

type Files interface {
	GetByID(context.Context, models.MediaFileID) (models.MediaFile, error)
}

type Library struct {
	albums Albums
	tracks Tracks
	files  Files
}

func NewLibrary(albums Albums, tracks Tracks, files Files) *Library {
	return &Library{albums: albums, tracks: tracks, files: files}
}

func (l *Library) Album(ctx context.Context, id models.AlbumID) (models.AlbumPage, error) {
	if id == "" {
		return models.AlbumPage{}, models.ErrAlbumNotFound
	}
	return l.albums.Album(ctx, id)
}

func (l *Library) FavoriteTracks(ctx context.Context, owner models.UserID) ([]models.Track, error) {
	if owner == "" {
		return nil, models.ErrUnauthorized
	}
	return l.tracks.FavoriteTracks(ctx, owner)
}

func (l *Library) SetFavorite(ctx context.Context, owner models.UserID, id models.TrackID, liked bool) error {
	if owner == "" {
		return models.ErrUnauthorized
	}
	if id == "" {
		return models.ErrTrackNotFound
	}
	return l.tracks.SetFavorite(ctx, owner, id, liked)
}

// PublicFile never exposes playlist covers through the unrestricted media route.
func (l *Library) PublicFile(ctx context.Context, id models.MediaFileID) (models.MediaFile, error) {
	file, err := l.files.GetByID(ctx, id)
	if err == nil && strings.HasPrefix(file.StorageKey, models.PlaylistCoverPrefix) {
		return models.MediaFile{}, models.ErrMediaFileNotFound
	}
	return file, err
}

func (l *Library) GetAudio(ctx context.Context, id models.TrackID) (models.MediaFile, error) {
	if id == "" {
		return models.MediaFile{}, models.ErrTrackNotFound
	}
	return l.tracks.GetAudio(ctx, id)
}

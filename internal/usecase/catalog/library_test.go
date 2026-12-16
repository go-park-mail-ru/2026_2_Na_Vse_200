package catalog

import (
	"context"
	"errors"
	"testing"

	"2026_2_Na_Vse_200/pkg/models"
)

type filesStub string

func (f filesStub) GetByID(context.Context, models.MediaFileID) (models.MediaFile, error) {
	return models.MediaFile{StorageKey: string(f)}, nil
}

func TestPublicFileAccess(t *testing.T) {
	for _, key := range []string{"album/cover.jpg", models.PlaylistCoverPrefix + "secret.jpg"} {
		file, err := NewLibrary(nil, nil, filesStub(key)).PublicFile(t.Context(), "file")
		if key == "album/cover.jpg" {
			if err != nil || file.StorageKey != key {
				t.Fatalf("public cover: %v", err)
			}
		} else if !errors.Is(err, models.ErrMediaFileNotFound) || file.StorageKey != "" {
			t.Fatal("private cover exposed")
		}
	}
}

func TestFavoritesNeedOwner(t *testing.T) {
	l := NewLibrary(nil, nil, nil)
	if _, err := l.FavoriteTracks(t.Context(), ""); !errors.Is(err, models.ErrUnauthorized) {
		t.Fatal(err)
	}
	if err := l.SetFavorite(t.Context(), "", "track", true); !errors.Is(err, models.ErrUnauthorized) {
		t.Fatal(err)
	}
}

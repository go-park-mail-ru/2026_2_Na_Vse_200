package artistrpc

import (
	"context"
	"errors"
	"testing"
	"time"

	artistv1 "2026_2_Na_Vse_200/artist-microservice/api/artist/v1"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/artist"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const artistID = "aaaaaaaa-0000-4000-8000-000000000001"

func TestGetArtistPage(t *testing.T) {
	release := time.Date(2001, time.February, 3, 0, 0, 0, 0, time.UTC)
	server := NewServer(artist.NewArtistUsecase(artistRepo{
		artist: models.Artist{ID: artistID, Name: "Молчат Дома", Biography: "Минская группа"},
		tracks: []models.Track{{ID: "bbbbbbbb-0000-4000-8000-000000000001", Title: "Судно", DurationMS: 186000}},
		albums: []models.Album{{ID: "cccccccc-0000-4000-8000-000000000001", Title: "Этажи", ReleaseDate: &release}},
	}))

	page, err := server.GetArtistPage(context.Background(), &artistv1.GetArtistPageRequest{
		ArtistId: artistID,
		Limit:    proto.Int32(3),
		Offset:   1,
	})
	if err != nil {
		t.Fatalf("GetArtistPage: %v", err)
	}
	if page.GetId() != artistID || page.GetName() != "Молчат Дома" || len(page.GetTracks()) != 1 || len(page.GetAlbums()) != 1 {
		t.Fatalf("неверная страница исполнителя: %+v", page)
	}
	if got := page.GetAlbums()[0].GetReleaseDate().AsTime(); !got.Equal(release) {
		t.Errorf("дата релиза = %s, ожидалась %s", got, release)
	}
}

func TestGetArtistPageErrors(t *testing.T) {
	tests := []struct {
		name string
		repo artistRepo
		req  *artistv1.GetArtistPageRequest
		code codes.Code
	}{
		{
			name: "некорректный ID",
			req:  &artistv1.GetArtistPageRequest{ArtistId: "bad-id"},
			code: codes.InvalidArgument,
		},
		{
			name: "некорректная страница",
			req:  &artistv1.GetArtistPageRequest{ArtistId: artistID, Limit: proto.Int32(0)},
			code: codes.InvalidArgument,
		},
		{
			name: "исполнитель не найден",
			repo: artistRepo{err: models.ErrArtistNotFound},
			req:  &artistv1.GetArtistPageRequest{ArtistId: artistID},
			code: codes.NotFound,
		},
		{
			name: "ошибка хранилища",
			repo: artistRepo{err: errors.New("database is unavailable")},
			req:  &artistv1.GetArtistPageRequest{ArtistId: artistID},
			code: codes.Internal,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := NewServer(artist.NewArtistUsecase(tt.repo))
			_, err := server.GetArtistPage(context.Background(), tt.req)
			if got := status.Code(err); got != tt.code {
				t.Errorf("код = %s, ожидался %s, ошибка: %v", got, tt.code, err)
			}
		})
	}
}

type artistRepo struct {
	artist models.Artist
	tracks []models.Track
	albums []models.Album
	err    error
}

func (r artistRepo) GetByID(context.Context, models.ArtistID) (models.Artist, error) {
	if r.err != nil {
		return models.Artist{}, r.err
	}
	return r.artist, nil
}

func (r artistRepo) Tracks(context.Context, models.ArtistID, int, int) ([]models.Track, error) {
	return r.tracks, nil
}

func (r artistRepo) Albums(context.Context, models.ArtistID, int, int) ([]models.Album, error) {
	return r.albums, nil
}

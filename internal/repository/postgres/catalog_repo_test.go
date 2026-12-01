package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"2026_2_Na_Vse_200/internal/models"
)

var trackCols = []string{"id", "title", "duration_ms", "cover_file_id", "artist_id", "artist_name"}
var artistCols = []string{"id", "name", "image_file_id"}
var albumCols = []string{"id", "title", "release_date", "cover_file_id", "artist_id", "artist_name"}

func trackRows() *sqlmock.Rows {
	return sqlmock.NewRows(trackCols).
		AddRow("t1", "Первый", 210, "cover1", "a1", "Артист Один").
		AddRow("t1", "Первый", 210, "cover1", "a2", "Артист Два").
		AddRow("t2", "Второй", 180, nil, nil, nil)
}

func albumRows() *sqlmock.Rows {
	release := time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)
	return sqlmock.NewRows(albumCols).
		AddRow("al1", "Альбом", release, "cover2", "a1", "Артист Один")
}

// TestHomeTracks проверяет сборку карточек треков из JOIN-строк с исполнителями.
func TestHomeTracks(t *testing.T) {
	pool, mock := newMockPool(t)
	mock.ExpectQuery("WITH selected_tracks").WithArgs(20).WillReturnRows(trackRows())

	repo := &CatalogRepo{pool: pool}
	tracks, err := repo.HomeTracks(context.Background(), 20)
	if err != nil {
		t.Fatalf("HomeTracks: %v", err)
	}
	if len(tracks) != 2 {
		t.Fatalf("треков = %d, ожидалось 2", len(tracks))
	}
	first := tracks[0]
	if first.ID != "t1" || first.Title != "Первый" || first.DurationMS != 210 {
		t.Errorf("неожиданный трек: %+v", first)
	}
	if len(first.Artists) != 2 || first.Artists[0].ID != "a1" || first.Artists[1].ID != "a2" {
		t.Errorf("исполнители не собраны из двух строк: %+v", first.Artists)
	}
	if first.CoverFileID == nil || first.CoverURL != "/api/v1/media/cover1" {
		t.Errorf("обложка: %+v, url %q", first.CoverFileID, first.CoverURL)
	}
	if tracks[1].CoverFileID != nil || tracks[1].CoverURL != "" {
		t.Errorf("обложка без файла должна остаться пустой: %+v", tracks[1].CoverFileID)
	}
}

// TestHomeArtists проверяет чтение исполнителей главной с необязательным изображением.
func TestHomeArtists(t *testing.T) {
	pool, mock := newMockPool(t)
	mock.ExpectQuery("SELECT id::text, name, image_file_id::text").WithArgs(5).
		WillReturnRows(sqlmock.NewRows(artistCols).
			AddRow("a1", "Артист Один", "img1").
			AddRow("a2", "Артист Два", nil))

	repo := &CatalogRepo{pool: pool}
	artists, err := repo.HomeArtists(context.Background(), 5)
	if err != nil {
		t.Fatalf("HomeArtists: %v", err)
	}
	if len(artists) != 2 {
		t.Fatalf("исполнителей = %d, ожидалось 2", len(artists))
	}
	if artists[0].ImageFileID == nil || artists[0].ImageURL != "/api/v1/media/img1" {
		t.Errorf("изображение: %+v, url %q", artists[0].ImageFileID, artists[0].ImageURL)
	}
	if artists[1].ImageFileID != nil {
		t.Errorf("без изображения ImageFileID должен быть nil: %+v", artists[1].ImageFileID)
	}
}

// TestHomeAlbums проверяет чтение альбомов с датой релиза и исполнителем.
func TestHomeAlbums(t *testing.T) {
	pool, mock := newMockPool(t)
	mock.ExpectQuery("WITH selected_albums").WithArgs(10).WillReturnRows(albumRows())

	repo := &CatalogRepo{pool: pool}
	albums, err := repo.HomeAlbums(context.Background(), 10)
	if err != nil {
		t.Fatalf("HomeAlbums: %v", err)
	}
	if len(albums) != 1 {
		t.Fatalf("альбомов = %d, ожидался 1", len(albums))
	}
	album := albums[0]
	if album.ReleaseDate == nil || !album.ReleaseDate.Equal(time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("дата релиза: %v", album.ReleaseDate)
	}
	if len(album.Artists) != 1 || album.Artists[0].Name != "Артист Один" {
		t.Errorf("исполнители альбома: %+v", album.Artists)
	}
}

// TestHomeEmptyLimit проверяет ранний выход без обращения к базе при нулевом лимите.
func TestHomeEmptyLimit(t *testing.T) {
	repo := &CatalogRepo{pool: mockPool{}}
	ctx := context.Background()
	for name, read := range map[string]func() (int, error){
		"tracks": func() (int, error) {
			tracks, err := repo.HomeTracks(ctx, 0)
			return len(tracks), err
		},
		"artists": func() (int, error) {
			artists, err := repo.HomeArtists(ctx, -1)
			return len(artists), err
		},
		"albums": func() (int, error) {
			albums, err := repo.HomeAlbums(ctx, 0)
			return len(albums), err
		},
	} {
		n, err := read()
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if n != 0 {
			t.Errorf("%s: ожидалась пустая выборка, получено %d", name, n)
		}
	}
}

// TestHomeTracksErrors проверяет ошибки запроса, сканирования и итерации строк.
func TestHomeTracksErrors(t *testing.T) {
	dbErr := errors.New("connection lost")
	tests := []struct {
		name  string
		setup func(mock sqlmock.Sqlmock)
	}{
		{
			name: "query error",
			setup: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("WITH selected_tracks").WithArgs(3).WillReturnError(dbErr)
			},
		},
		{
			name: "scan error",
			setup: func(mock sqlmock.Sqlmock) {
				mock.ExpectQuery("WITH selected_tracks").WithArgs(3).
					WillReturnRows(sqlmock.NewRows(trackCols).AddRow("t1", "Первый", "bad-int", nil, nil, nil))
			},
		},
		{
			name: "row error",
			setup: func(mock sqlmock.Sqlmock) {
				rows := trackRows()
				rows.RowError(0, dbErr)
				mock.ExpectQuery("WITH selected_tracks").WithArgs(3).WillReturnRows(rows)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, mock := newMockPool(t)
			tt.setup(mock)
			repo := &CatalogRepo{pool: pool}
			if _, err := repo.HomeTracks(context.Background(), 3); err == nil {
				t.Error("ожидалась ошибка")
			}
		})
	}
}

// TestSearch проверяет, что поиск по всем разделам собирает три выборки.
func TestSearch(t *testing.T) {
	pool, mock := newMockPool(t)
	mock.ExpectQuery("WITH selected_tracks").WithArgs("кино,музыка", 10, 0).WillReturnRows(trackRows())
	mock.ExpectQuery("WITH matching_tracks").WithArgs("кино,музыка", 10, 0).
		WillReturnRows(sqlmock.NewRows(artistCols).AddRow("a1", "Артист Один", "img1"))
	mock.ExpectQuery("WITH selected_albums").WithArgs("кино,музыка", 10, 0).WillReturnRows(albumRows())

	repo := &CatalogRepo{pool: pool}
	result, err := repo.Search(context.Background(), models.SearchQuery{
		Text: "Кино Музыка", Kind: models.SearchAll, Limit: 10, Offset: 0,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Tracks) != 2 || len(result.Artists) != 1 || len(result.Albums) != 1 {
		t.Errorf("результат: %+v", result)
	}
}

// TestSearchTracksOnly проверяет поиск только по трекам без запросов к другим разделам.
func TestSearchTracksOnly(t *testing.T) {
	pool, mock := newMockPool(t)
	mock.ExpectQuery("WITH selected_tracks").WithArgs("север", 5, 2).WillReturnRows(trackRows())

	repo := &CatalogRepo{pool: pool}
	result, err := repo.Search(context.Background(), models.SearchQuery{
		Text: "СёВер", Kind: models.SearchTracks, Limit: 5, Offset: 2,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(result.Tracks) != 2 || result.Artists != nil || result.Albums != nil {
		t.Errorf("результат: %+v", result)
	}
}

// TestAlbumPage проверяет чтение альбома вместе с треками и отсутствие альбома.
func TestAlbumPage(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		id := "11111111-1111-4111-8111-111111111111"
		mock.ExpectQuery("WITH selected_albums").WithArgs(id).WillReturnRows(albumRows())
		mock.ExpectQuery("WITH selected_tracks").WithArgs(id).WillReturnRows(trackRows())

		repo := &CatalogRepo{pool: pool}
		page, err := repo.Album(context.Background(), models.AlbumID(id))
		if err != nil {
			t.Fatalf("Album: %v", err)
		}
		if page.Album.ID != "al1" || len(page.Tracks) != 2 {
			t.Errorf("страница: %+v", page)
		}
	})

	t.Run("not found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		id := "22222222-2222-4222-8222-222222222222"
		mock.ExpectQuery("WITH selected_albums").WithArgs(id).
			WillReturnRows(sqlmock.NewRows(albumCols))

		repo := &CatalogRepo{pool: pool}
		if _, err := repo.Album(context.Background(), models.AlbumID(id)); !errors.Is(err, models.ErrAlbumNotFound) {
			t.Errorf("ожидалась ErrAlbumNotFound, получено %v", err)
		}
	})
}

// TestFavoriteTracks проверяет чтение избранных треков владельца.
func TestFavoriteTracks(t *testing.T) {
	pool, mock := newMockPool(t)
	owner := "33333333-3333-4333-8333-333333333333"
	mock.ExpectQuery("WITH selected_tracks").WithArgs(owner).WillReturnRows(trackRows())

	repo := &TrackRepo{pool: pool}
	tracks, err := repo.FavoriteTracks(context.Background(), models.UserID(owner))
	if err != nil {
		t.Fatalf("FavoriteTracks: %v", err)
	}
	if len(tracks) != 2 {
		t.Errorf("треков = %d, ожидалось 2", len(tracks))
	}
}

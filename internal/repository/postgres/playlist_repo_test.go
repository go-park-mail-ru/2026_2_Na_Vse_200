package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"2026_2_Na_Vse_200/internal/usecase/playlist"
	"2026_2_Na_Vse_200/pkg/models"
)

var playlistCols = []string{"id", "title", "description", "cover_file_id", "is_shared"}

const (
	playlistForUpdateQuery = `FROM playlist p WHERE p\.owner_id.*FOR UPDATE`
	unavailableTracksQuery = `SELECT COALESCE\(array_agg`
)

func playlistRow(cover any) *sqlmock.Rows {
	return sqlmock.NewRows(playlistCols).AddRow("pl1", "Для тренировки", "бег", cover, false)
}

func newPlaylistRepo(t *testing.T) (*PlaylistRepo, sqlmock.Sqlmock) {
	t.Helper()
	pool, mock := newMockPool(t)
	return &PlaylistRepo{pool: pool}, mock
}

// TestPlaylistList проверяет карточки плейлистов владельца с числом треков.
func TestPlaylistList(t *testing.T) {
	repo, mock := newPlaylistRepo(t)
	owner := "11111111-1111-4111-8111-111111111111"
	mock.ExpectQuery("FROM playlist p WHERE p.owner_id").WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"id", "title", "description", "cover_file_id", "track_count"}).
			AddRow("pl1", "Для тренировки", "бег", "c1", 3).
			AddRow("pl2", "Вечером", "", nil, 0))

	pages, err := repo.List(context.Background(), models.UserID(owner))
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(pages) != 2 {
		t.Fatalf("плейлистов = %d, ожидалось 2", len(pages))
	}
	if pages[0].TrackCount != 3 || pages[0].Title != "Для тренировки" {
		t.Errorf("первая карточка: %+v", pages[0])
	}
	if pages[0].CoverFileID == nil || *pages[0].CoverFileID != "c1" {
		t.Errorf("обложка: %+v", pages[0].CoverFileID)
	}
	if pages[1].CoverFileID != nil {
		t.Errorf("без обложки CoverFileID должен быть nil: %+v", pages[1].CoverFileID)
	}
}

// TestPlaylistGet проверяет чтение плейлиста по каноническому ID с треками.
func TestPlaylistGet(t *testing.T) {
	owner := "11111111-1111-4111-8111-111111111111"
	id := "22222222-2222-4222-8222-222222222222"

	t.Run("found", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectQuery("FROM playlist p WHERE p.owner_id").WithArgs(owner, id, id).
			WillReturnRows(playlistRow("c1"))
		mock.ExpectQuery("WITH selected_tracks").WithArgs("pl1").WillReturnRows(trackRows())
		mock.ExpectRollback()

		page, err := repo.Get(context.Background(), models.UserID(owner), id)
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if page.ID != "pl1" || page.TrackCount != 2 || len(page.Tracks) != 2 {
			t.Errorf("страница: %+v", page)
		}
	})

	t.Run("not found", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectQuery("FROM playlist p WHERE p.owner_id").WithArgs(owner, id, id).
			WillReturnRows(sqlmock.NewRows(playlistCols))
		mock.ExpectRollback()

		if _, err := repo.Get(context.Background(), models.UserID(owner), id); !errors.Is(err, models.ErrPlaylistNotFound) {
			t.Errorf("ожидалась ErrPlaylistNotFound, получено %v", err)
		}
	})
}

// TestPlaylistSaveCreate проверяет создание плейлиста без обложки.
func TestPlaylistSaveCreate(t *testing.T) {
	repo, mock := newPlaylistRepo(t)
	owner := "11111111-1111-4111-8111-111111111111"
	input := playlist.WriteInput{Name: "Новый", Description: "тест"}

	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO playlist").WithArgs(owner, input.Name, input.Description, nil).
		WillReturnRows(playlistRow(nil))
	mock.ExpectQuery("WITH selected_tracks").WithArgs("pl1").WillReturnRows(trackRows())
	mock.ExpectCommit()

	result, err := repo.Write(context.Background(), models.UserID(owner), input)
	page := result.Import.Playlist
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if page.ID != "pl1" || page.Title != "Для тренировки" {
		t.Errorf("страница: %+v", page)
	}
	if len(page.Tracks) != 2 || page.TrackCount != 2 {
		t.Errorf("треки: %+v, count %d", page.Tracks, page.TrackCount)
	}
}

// TestPlaylistSaveUpdateWithCover проверяет обновление плейлиста с новой обложкой.
func TestPlaylistSaveUpdateWithCover(t *testing.T) {
	repo, mock := newPlaylistRepo(t)
	owner := "11111111-1111-4111-8111-111111111111"
	input := playlist.WriteInput{
		ID: "pl1", Name: "Обновлённый", Description: "тест",
		Cover: &models.MediaFile{StorageKey: "images/playlists/new.jpg", MIMEType: "image/jpeg", ByteSize: 4},
	}

	mock.ExpectBegin()
	mock.ExpectQuery(playlistForUpdateQuery).WithArgs(owner, nil, "pl1").
		WillReturnRows(playlistRow("old-cover"))
	mock.ExpectQuery("INSERT INTO media_file").WithArgs(input.Cover.StorageKey, input.Cover.MIMEType, input.Cover.ByteSize).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("new-cover"))
	mock.ExpectQuery("UPDATE playlist AS p").WithArgs("pl1", input.Name, input.Description, models.MediaFileID("new-cover")).
		WillReturnRows(playlistRow("new-cover"))
	mock.ExpectQuery("WITH selected_tracks").WithArgs("pl1").WillReturnRows(trackRows())
	mock.ExpectQuery("DELETE FROM media_file").WithArgs(models.MediaFileID("old-cover"), models.PlaylistCoverPrefix+"%").
		WillReturnRows(sqlmock.NewRows([]string{"storage_key"}).AddRow("covers/old.jpg"))
	mock.ExpectCommit()

	result, err := repo.Write(context.Background(), models.UserID(owner), input)
	page := result.Import.Playlist
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if page.CoverFileID == nil || *page.CoverFileID != "new-cover" {
		t.Errorf("обложка: %+v", page.CoverFileID)
	}
	if result.OldCoverKey != "covers/old.jpg" {
		t.Errorf("ключ прежней обложки: %q", result.OldCoverKey)
	}
}

// TestPlaylistImport проверяет первичный импорт и повторный импорт по legacy ID.
func TestPlaylistImport(t *testing.T) {
	owner := "11111111-1111-4111-8111-111111111111"
	input := playlist.WriteInput{Name: "Импорт", LegacyID: "legacy-7"}
	valid := "33333333-3333-4333-8333-333333333333"

	t.Run("first import", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO playlist_import").WithArgs(owner, "legacy-7").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("INSERT INTO playlist").WithArgs(owner, input.Name, input.Description, nil).
			WillReturnRows(playlistRow(nil))
		mock.ExpectQuery(unavailableTracksQuery).WithArgs("pl1", valid).
			WillReturnRows(sqlmock.NewRows([]string{"unavailable"}).AddRow(""))
		mock.ExpectExec("UPDATE playlist_import SET playlist_id").WithArgs(owner, "legacy-7", "pl1", "bad-id").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("WITH selected_tracks").WithArgs("pl1").WillReturnRows(trackRows())
		mock.ExpectCommit()

		write := input
		write.TrackIDs = []string{valid, "bad-id"}
		written, err := repo.Write(context.Background(), models.UserID(owner), write)
		result := written.Import
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		if !result.Created {
			t.Error("ожидался Created для нового плейлиста")
		}
		if len(result.SkippedTrackIDs) != 1 || result.SkippedTrackIDs[0] != "bad-id" {
			t.Errorf("пропущенные треки: %v", result.SkippedTrackIDs)
		}
	})

	t.Run("duplicate import", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO playlist_import").WithArgs(owner, "legacy-7").
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT playlist_id::text, skipped_track_ids").WithArgs(owner, "legacy-7").
			WillReturnRows(sqlmock.NewRows([]string{"playlist_id", "skipped_track_ids"}).
				AddRow("pl1", "bad-id"))
		mock.ExpectQuery(playlistForUpdateQuery).WithArgs(owner, nil, "pl1").
			WillReturnRows(playlistRow(nil))
		mock.ExpectQuery("WITH selected_tracks").WithArgs("pl1").WillReturnRows(trackRows())
		mock.ExpectRollback()

		write := input
		write.TrackIDs = []string{valid}
		written, err := repo.Write(context.Background(), models.UserID(owner), write)
		result := written.Import
		if err != nil {
			t.Fatalf("Import: %v", err)
		}
		if result.Created {
			t.Error("повторный импорт не должен помечаться Created")
		}
		if result.Playlist.ID != "pl1" {
			t.Errorf("плейлист: %+v", result.Playlist)
		}
		if len(result.SkippedTrackIDs) != 1 || result.SkippedTrackIDs[0] != "bad-id" {
			t.Errorf("пропущенные треки из записи импорта: %v", result.SkippedTrackIDs)
		}
	})
	t.Run("duplicate import deleted concurrently", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectExec("INSERT INTO playlist_import").WithArgs(owner, "legacy-7").
			WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectQuery("SELECT playlist_id::text, skipped_track_ids").WithArgs(owner, "legacy-7").
			WillReturnRows(sqlmock.NewRows([]string{"playlist_id", "skipped_track_ids"}))
		mock.ExpectRollback()

		if _, err := repo.Write(t.Context(), models.UserID(owner), input); !errors.Is(err, models.ErrPlaylistImportDeleted) {
			t.Fatalf("ожидалась ErrPlaylistImportDeleted, получено %v", err)
		}
	})
	t.Run("import not found", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT playlist_id::text, skipped_track_ids").WithArgs(owner, "legacy-7").
			WillReturnRows(sqlmock.NewRows([]string{"playlist_id", "skipped_track_ids"}))
		mock.ExpectRollback()
		if _, err := repo.FindImport(t.Context(), models.UserID(owner), input.LegacyID); !errors.Is(err, models.ErrPlaylistNotFound) {
			t.Fatalf("ожидалась ErrPlaylistNotFound, получено %v", err)
		}
	})
}

// TestPlaylistChangeTracks проверяет добавление и удаление треков из плейлиста.
func TestPlaylistChangeTracks(t *testing.T) {
	owner := "11111111-1111-4111-8111-111111111111"
	id := "22222222-2222-4222-8222-222222222222"

	t.Run("add", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		track := "33333333-3333-4333-8333-333333333333"
		mock.ExpectBegin()
		mock.ExpectQuery(playlistForUpdateQuery).WithArgs(owner, id, id).
			WillReturnRows(playlistRow(nil))
		mock.ExpectQuery(unavailableTracksQuery).WithArgs("pl1", track).
			WillReturnRows(sqlmock.NewRows([]string{"unavailable"}).AddRow(""))
		mock.ExpectExec("UPDATE playlist SET revision").WithArgs("pl1").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("WITH selected_tracks").WithArgs("pl1").WillReturnRows(trackRows())
		mock.ExpectCommit()

		page, err := repo.ChangeTracks(context.Background(), models.UserID(owner), id,
			models.PlaylistTrackChange{Add: []string{track}})
		if err != nil {
			t.Fatalf("ChangeTracks: %v", err)
		}
		if page.TrackCount != 2 {
			t.Errorf("страница: %+v", page)
		}
	})

	t.Run("add unpublished", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		track := "44444444-4444-4444-8444-444444444444"
		mock.ExpectBegin()
		mock.ExpectQuery(playlistForUpdateQuery).WithArgs(owner, id, id).
			WillReturnRows(playlistRow(nil))
		mock.ExpectQuery(unavailableTracksQuery).WithArgs("pl1", track).
			WillReturnRows(sqlmock.NewRows([]string{"unavailable"}).AddRow(track))
		mock.ExpectRollback()

		_, err := repo.ChangeTracks(context.Background(), models.UserID(owner), id,
			models.PlaylistTrackChange{Add: []string{track}})
		if !errors.Is(err, models.ErrTrackNotFound) {
			t.Errorf("ожидалась ErrTrackNotFound, получено %v", err)
		}
	})

	t.Run("remove", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		track := "55555555-5555-4555-8555-555555555555"
		mock.ExpectBegin()
		mock.ExpectQuery(playlistForUpdateQuery).WithArgs(owner, id, id).
			WillReturnRows(playlistRow(nil))
		mock.ExpectExec("DELETE FROM playlist_item").WithArgs("pl1", track).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectExec("UPDATE playlist SET revision").WithArgs("pl1").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("WITH selected_tracks").WithArgs("pl1").WillReturnRows(trackRows())
		mock.ExpectCommit()

		if _, err := repo.ChangeTracks(context.Background(), models.UserID(owner), id,
			models.PlaylistTrackChange{Remove: models.TrackID(track)}); err != nil {
			t.Fatalf("ChangeTracks: %v", err)
		}
	})
}

// TestPlaylistDelete проверяет удаление плейлиста с обложкой и без неё.
func TestPlaylistDelete(t *testing.T) {
	owner := "11111111-1111-4111-8111-111111111111"
	id := "22222222-2222-4222-8222-222222222222"

	t.Run("without cover", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectQuery(playlistForUpdateQuery).WithArgs(owner, id, id).
			WillReturnRows(playlistRow(nil))
		mock.ExpectExec("DELETE FROM playlist WHERE id").WithArgs("pl1").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		if key, err := repo.Delete(context.Background(), models.UserID(owner), id); err != nil || key != "" {
			t.Fatalf("Delete: %q, %v", key, err)
		}
	})

	t.Run("with cover", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectQuery(playlistForUpdateQuery).WithArgs(owner, id, id).
			WillReturnRows(playlistRow("c1"))
		mock.ExpectExec("DELETE FROM playlist WHERE id").WithArgs("pl1").
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectQuery("DELETE FROM media_file").WithArgs(models.MediaFileID("c1"), models.PlaylistCoverPrefix+"%").
			WillReturnRows(sqlmock.NewRows([]string{"storage_key"}).AddRow("covers/c1.jpg"))
		mock.ExpectCommit()

		if key, err := repo.Delete(context.Background(), models.UserID(owner), id); err != nil || key != "covers/c1.jpg" {
			t.Fatalf("Delete: %q, %v", key, err)
		}
	})
}

// TestPlaylistCover проверяет выдачу обложки только владельцу и только его файла.
func TestPlaylistCover(t *testing.T) {
	owner := "11111111-1111-4111-8111-111111111111"
	id := "22222222-2222-4222-8222-222222222222"
	coverID := "abcdef01-2345-4678-9abc-def012345678"

	for _, fileID := range []string{coverID, strings.ToUpper(coverID), "{" + coverID + "}", strings.ReplaceAll(coverID, "-", "")} {
		t.Run("own cover/"+fileID, func(t *testing.T) {
			repo, mock := newPlaylistRepo(t)
			mock.ExpectBegin()
			mock.ExpectQuery("FROM playlist p WHERE p.owner_id").WithArgs(owner, id, id).
				WillReturnRows(playlistRow(coverID))
			mock.ExpectQuery("SELECT id::text, storage_key, mime_type").WithArgs(coverID).WillReturnRows(mediaRow())
			mock.ExpectRollback()

			file, err := repo.Cover(context.Background(), models.UserID(owner), id, fileID)
			if err != nil {
				t.Fatalf("Cover: %v", err)
			}
			if file.StorageKey != "audio/t1.wav" {
				t.Errorf("файл: %+v", file)
			}
		})
	}

	t.Run("foreign file id", func(t *testing.T) {
		repo, mock := newPlaylistRepo(t)
		mock.ExpectBegin()
		mock.ExpectQuery("FROM playlist p WHERE p.owner_id").WithArgs(owner, id, id).
			WillReturnRows(playlistRow(coverID))
		mock.ExpectRollback()

		if _, err := repo.Cover(context.Background(), models.UserID(owner), id, "33333333-3333-4333-8333-333333333333"); !errors.Is(err, models.ErrPlaylistNotFound) {
			t.Errorf("ожидалась ErrPlaylistNotFound, получено %v", err)
		}
	})
	t.Run("invalid file id", func(t *testing.T) {
		repo, _ := newPlaylistRepo(t)
		if _, err := repo.Cover(t.Context(), models.UserID(owner), id, "invalid"); !errors.Is(err, models.ErrPlaylistNotFound) {
			t.Errorf("ожидалась ErrPlaylistNotFound, получено %v", err)
		}
	})
}

// TestAppendPlaylistTracks проверяет обработку невалидных ID без запросов к базе.
func TestAppendPlaylistTracks(t *testing.T) {
	t.Run("invalid id required", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectBegin()
		mock.ExpectRollback()

		tx, err := pool.Begin(context.Background())
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		defer tx.Rollback(context.Background())
		if _, err := appendPlaylistTracks(context.Background(), tx, "pl1", []string{"bad-id"}, _requirePublishedTracks); !errors.Is(err, models.ErrTrackNotFound) {
			t.Errorf("ожидалась ErrTrackNotFound, получено %v", err)
		}
	})

	t.Run("invalid id skipped and deduped", func(t *testing.T) {
		pool, mock := newMockPool(t)
		valid := "66666666-6666-4666-8666-666666666666"
		mock.ExpectBegin()
		mock.ExpectQuery(unavailableTracksQuery).WithArgs("pl1", valid).
			WillReturnRows(sqlmock.NewRows([]string{"unavailable"}).AddRow(""))
		mock.ExpectRollback()

		tx, err := pool.Begin(context.Background())
		if err != nil {
			t.Fatalf("Begin: %v", err)
		}
		defer tx.Rollback(context.Background())
		skipped, err := appendPlaylistTracks(context.Background(), tx, "pl1",
			[]string{"raw-bad", "raw-bad", valid, valid}, _skipUnavailableTracks)
		if err != nil {
			t.Fatalf("appendPlaylistTracks: %v", err)
		}
		if len(skipped) != 1 || skipped[0] != "raw-bad" {
			t.Errorf("пропущенные: %v", skipped)
		}
	})
}

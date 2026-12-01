package postgres

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"2026_2_Na_Vse_200/internal/models"
)

const trackByIDCols = "id, uploader_id, title, audio_file_id, cover_file_id, status, duration_ms"

func trackByIDRow() *sqlmock.Rows {
	return sqlmock.NewRows([]string{"id", "uploader_id", "title", "audio_file_id", "cover_file_id", "status", "duration_ms"}).
		AddRow("t1", "u1", "Первый", "audio1", "cover1", "published", 210)
}

// TestTrackGetByID проверяет чтение трека с обложкой и списком исполнителей.
func TestTrackGetByID(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectQuery("SELECT t.id::text, t.uploader_id::text").WithArgs("t1").WillReturnRows(trackByIDRow())
		mock.ExpectQuery("SELECT a.id::text, a.name FROM artist").WithArgs("t1").
			WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).
				AddRow("a1", "Артист Один").AddRow("a2", "Артист Два"))

		repo := &TrackRepo{pool: pool}
		track, err := repo.GetByID(context.Background(), "t1")
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if track.UploaderID != "u1" || track.Status != "published" || track.DurationMS != 210 {
			t.Errorf("трек: %+v", track)
		}
		if track.CoverFileID == nil || *track.CoverFileID != "cover1" {
			t.Errorf("обложка: %+v", track.CoverFileID)
		}
		if len(track.Artists) != 2 || track.Artists[0].Name != "Артист Один" {
			t.Errorf("исполнители: %+v", track.Artists)
		}
	})

	t.Run("not found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectQuery("SELECT t.id::text, t.uploader_id::text").WithArgs("t2").
			WillReturnRows(sqlmock.NewRows([]string{"id", "uploader_id", "title", "audio_file_id", "cover_file_id", "status", "duration_ms"}))

		repo := &TrackRepo{pool: pool}
		if _, err := repo.GetByID(context.Background(), "t2"); !errors.Is(err, models.ErrTrackNotFound) {
			t.Errorf("ожидалась ErrTrackNotFound, получено %v", err)
		}
	})
}

// TestTrackGetAudio проверяет выдачу аудио опубликованного трека и его отсутствие.
func TestTrackGetAudio(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectQuery("SELECT m.id::text, m.storage_key").WithArgs("t1").WillReturnRows(mediaRow())

		repo := &TrackRepo{pool: pool}
		file, err := repo.GetAudio(context.Background(), "t1")
		if err != nil {
			t.Fatalf("GetAudio: %v", err)
		}
		if file.StorageKey != "audio/t1.wav" {
			t.Errorf("файл: %+v", file)
		}
	})

	t.Run("not found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectQuery("SELECT m.id::text, m.storage_key").WithArgs("t2").
			WillReturnRows(sqlmock.NewRows(mediaCols))

		repo := &TrackRepo{pool: pool}
		if _, err := repo.GetAudio(context.Background(), "t2"); !errors.Is(err, models.ErrTrackNotFound) {
			t.Errorf("ожидалась ErrTrackNotFound, получено %v", err)
		}
	})
}

// TestSetFavorite проверяет добавление и удаление трека из избранного.
func TestSetFavorite(t *testing.T) {
	owner, track := models.UserID("u1"), models.TrackID("t1")

	t.Run("like published", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT EXISTS").WithArgs(string(owner), string(track)).
			WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
		mock.ExpectCommit()

		repo := &TrackRepo{pool: pool}
		if err := repo.SetFavorite(context.Background(), owner, track, true); err != nil {
			t.Fatalf("SetFavorite: %v", err)
		}
	})

	t.Run("like missing track", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT EXISTS").WithArgs(string(owner), string(track)).
			WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
		mock.ExpectRollback()

		repo := &TrackRepo{pool: pool}
		if err := repo.SetFavorite(context.Background(), owner, track, true); !errors.Is(err, models.ErrTrackNotFound) {
			t.Errorf("ожидалась ErrTrackNotFound, получено %v", err)
		}
	})

	t.Run("unlike", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM favorite_track").WithArgs(string(owner), string(track)).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		repo := &TrackRepo{pool: pool}
		if err := repo.SetFavorite(context.Background(), owner, track, false); err != nil {
			t.Fatalf("SetFavorite: %v", err)
		}
	})
}

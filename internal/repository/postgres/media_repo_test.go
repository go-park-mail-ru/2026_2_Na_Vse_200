package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"2026_2_Na_Vse_200/internal/models"
)

var mediaCols = []string{"id", "storage_key", "mime_type", "byte_size", "duration_ms", "created_at", "updated_at"}

func mediaRow() *sqlmock.Rows {
	created := time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)
	return sqlmock.NewRows(mediaCols).
		AddRow("m1", "audio/t1.wav", "audio/wav", int64(1024), int64(210000), created, created)
}

// TestMediaCreate проверяет INSERT метаданных файла в транзакции.
func TestMediaCreate(t *testing.T) {
	pool, mock := newMockPool(t)
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO media_file").WithArgs("audio/t1.wav", "audio/wav", int64(1024), int64(210000)).
		WillReturnRows(sqlmock.NewRows([]string{"id", "created_at", "updated_at"}).
			AddRow("m1", time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC), time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC)))
	mock.ExpectCommit()

	repo := &MediaRepo{pool: pool}
	file := models.MediaFile{StorageKey: "audio/t1.wav", MIMEType: "audio/wav", ByteSize: 1024, DurationMS: int64Ptr(210000)}
	saved, err := repo.Create(context.Background(), file)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if saved.ID != "m1" || saved.CreatedAt.IsZero() {
		t.Errorf("сохранённый файл: %+v", saved)
	}
}

func int64Ptr(v int64) *int64 { return &v }

// TestMediaCreateError проверяет, что ошибка вставки заворачивается с контекстом.
func TestMediaCreateError(t *testing.T) {
	pool, mock := newMockPool(t)
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO media_file").WillReturnError(errors.New("disk full"))
	mock.ExpectRollback()

	repo := &MediaRepo{pool: pool}
	if _, err := repo.Create(context.Background(), models.MediaFile{}); err == nil {
		t.Error("ожидалась ошибка")
	}
}

// TestMediaGetByID проверяет чтение метаданных и отсутствие файла.
func TestMediaGetByID(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectQuery("SELECT id::text, storage_key").WithArgs("m1").WillReturnRows(mediaRow())

		repo := &MediaRepo{pool: pool}
		file, err := repo.GetByID(context.Background(), "m1")
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if file.StorageKey != "audio/t1.wav" || file.MIMEType != "audio/wav" || file.ByteSize != 1024 {
			t.Errorf("файл: %+v", file)
		}
		if file.DurationMS == nil || *file.DurationMS != 210000 {
			t.Errorf("длительность: %+v", file.DurationMS)
		}
	})

	t.Run("not found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		mock.ExpectQuery("SELECT id::text, storage_key").WithArgs("m2").
			WillReturnRows(sqlmock.NewRows(mediaCols))

		repo := &MediaRepo{pool: pool}
		if _, err := repo.GetByID(context.Background(), "m2"); !errors.Is(err, models.ErrMediaFileNotFound) {
			t.Errorf("ожидалась ErrMediaFileNotFound, получено %v", err)
		}
	})
}

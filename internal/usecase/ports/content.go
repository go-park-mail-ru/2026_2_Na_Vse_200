package ports

import (
	"2026_2_Na_Vse_200/pkg/models"
	"context"
)

// MediaRepository сохраняет метаданные файлов без их содержимого.
type MediaRepository interface {
	Create(ctx context.Context, file models.MediaFile) (models.MediaFile, error)
	GetByID(ctx context.Context, id models.MediaFileID) (models.MediaFile, error)
}

// TrackRepository читает опубликованные треки и метаданные их аудиофайлов.
type TrackRepository interface {
	GetByID(ctx context.Context, id models.TrackID) (models.Track, error)
	GetAudio(ctx context.Context, id models.TrackID) (models.MediaFile, error)
}

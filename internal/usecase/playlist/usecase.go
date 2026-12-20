package playlist

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
	"uuid"

	"2026_2_Na_Vse_200/pkg/events"
	"2026_2_Na_Vse_200/pkg/models"
)

var (
	ErrImportAccountChanged = errors.New("playlist import account changed")
	ErrCommitUnknown        = errors.New("playlist commit result unknown")
)

type ValidationError struct{ Message string }

func (e ValidationError) Error() string { return e.Message }

type ImportInput struct {
	Playlist        models.PlaylistInput
	LegacyID        string
	SourceAccountID string
	TrackIDs        []string
}

type WriteInput struct {
	ID          string
	Name        string
	Description string
	Cover       *models.MediaFile
	LegacyID    string
	TrackIDs    []string
}

type WriteResult struct {
	Import      models.PlaylistImportResult
	OldCoverKey string
}

type Repository interface {
	SetShare(context.Context, models.UserID, string, string) (string, error)
	Shared(context.Context, string) (models.PlaylistPage, error)
	SharedCover(context.Context, string) (models.MediaFile, error)

	List(context.Context, models.UserID) ([]models.PlaylistPage, error)
	Get(context.Context, models.UserID, string) (models.PlaylistPage, error)
	Write(context.Context, models.UserID, WriteInput) (WriteResult, error)
	FindImport(context.Context, models.UserID, string) (models.PlaylistImportResult, error)
	ChangeTracks(context.Context, models.UserID, string, models.PlaylistTrackChange) (models.PlaylistPage, error)
	Delete(context.Context, models.UserID, string) (string, error)
	Cover(context.Context, models.UserID, string, string) (models.MediaFile, error)
}

type CoverStorage interface {
	Save(string, io.Reader) error
	Remove(string) error
}

type Usecase struct {
	events events.EventSink
	repo   Repository
	blobs  CoverStorage
}

func New(repo Repository, blobs CoverStorage) *Usecase {
	return &Usecase{repo: repo, blobs: blobs}
}

func (u *Usecase) List(ctx context.Context, owner models.UserID) ([]models.PlaylistPage, error) {
	return u.repo.List(ctx, owner)
}

func (u *Usecase) Get(ctx context.Context, owner models.UserID, id string) (models.PlaylistPage, error) {
	return u.repo.Get(ctx, owner, id)
}

func (u *Usecase) Cover(ctx context.Context, owner models.UserID, id, fileID string) (models.MediaFile, error) {
	return u.repo.Cover(ctx, owner, id, fileID)
}

func (u *Usecase) ChangeTracks(ctx context.Context, owner models.UserID, id string, change models.PlaylistTrackChange) (models.PlaylistPage, error) {
	for _, trackID := range change.Add {
		if trackID == "" || !utf8.ValidString(trackID) || strings.ContainsRune(trackID, 0) {
			return models.PlaylistPage{}, ValidationError{Message: "Некорректный список track_ids."}
		}
	}
	return u.repo.ChangeTracks(ctx, owner, id, change)
}

func (u *Usecase) Save(ctx context.Context, owner models.UserID, id string, input models.PlaylistInput) (models.PlaylistPage, error) {
	write, err := validateDetails(input)
	if err != nil {
		return models.PlaylistPage{}, err
	}
	write.ID = id
	result, err := u.write(ctx, owner, write, input)
	return result.Playlist, err
}

func (u *Usecase) Import(ctx context.Context, owner models.UserID, input ImportInput) (models.PlaylistImportResult, error) {
	write, err := validateDetails(input.Playlist)
	if err != nil {
		return models.PlaylistImportResult{}, err
	}
	id := input.LegacyID
	if id == "" || id == "." || id == ".." || len(id) > 128 || !utf8.ValidString(id) || strings.ContainsAny(id, "/\\\x00") || input.TrackIDs == nil {
		return models.PlaylistImportResult{}, ValidationError{Message: "Некорректные данные для импорта плейлиста."}
	}
	for _, trackID := range input.TrackIDs {
		if trackID == "" || !utf8.ValidString(trackID) || strings.ContainsRune(trackID, 0) {
			return models.PlaylistImportResult{}, ValidationError{Message: "Некорректный список track_ids."}
		}
	}
	if input.SourceAccountID != "" && input.SourceAccountID != string(owner) {
		sourceID, sourceErr := uuid.Parse(input.SourceAccountID)
		ownerID, ownerErr := uuid.Parse(string(owner))
		if sourceErr != nil || ownerErr != nil || sourceID != ownerID {
			return models.PlaylistImportResult{}, ErrImportAccountChanged
		}
	}
	if len(input.Playlist.Cover) > 0 {
		result, err := u.repo.FindImport(ctx, owner, id)
		if !errors.Is(err, models.ErrPlaylistNotFound) {
			return result, err
		}
	}
	write.LegacyID = id
	write.TrackIDs = input.TrackIDs
	return u.write(ctx, owner, write, input.Playlist)
}

func validateDetails(input models.PlaylistInput) (WriteInput, error) {
	name := strings.TrimSpace(input.Name)
	description := strings.TrimSpace(input.Description)
	switch {
	case name == "" || utf8.RuneCountInString(name) > 100:
		return WriteInput{}, ValidationError{Message: "Введите название от 1 до 100 символов."}
	case utf8.RuneCountInString(description) > 500:
		return WriteInput{}, ValidationError{Message: "Описание должно быть не длиннее 500 символов."}
	case !utf8.ValidString(name) || !utf8.ValidString(description) || strings.ContainsRune(name, 0) || strings.ContainsRune(description, 0):
		return WriteInput{}, ValidationError{Message: "Некорректные символы в полях плейлиста."}
	}
	return WriteInput{Name: name, Description: description}, nil
}

func (u *Usecase) write(ctx context.Context, owner models.UserID, write WriteInput, input models.PlaylistInput) (models.PlaylistImportResult, error) {
	if len(input.Cover) > 0 {
		extension := ".jpg"
		if input.CoverMIME == "image/png" {
			extension = ".png"
		}
		key := models.PlaylistCoverPrefix + uuid.New().String() + extension
		if err := u.blobs.Save(key, bytes.NewReader(input.Cover)); err != nil {
			return models.PlaylistImportResult{}, fmt.Errorf("save playlist cover: %w", err)
		}
		write.Cover = &models.MediaFile{StorageKey: key, MIMEType: input.CoverMIME, ByteSize: int64(len(input.Cover))}
	}

	result, err := u.repo.Write(ctx, owner, write)
	reusedImport := write.LegacyID != "" && !result.Import.Created
	if write.Cover != nil && (err != nil || reusedImport) && !errors.Is(err, ErrCommitUnknown) {
		u.removeCover(ctx, write.Cover.StorageKey)
	}
	if err == nil && result.OldCoverKey != "" {
		u.removeCover(ctx, result.OldCoverKey)
	}
	return result.Import, err
}

func (u *Usecase) Delete(ctx context.Context, owner models.UserID, id string) error {
	key, err := u.repo.Delete(ctx, owner, id)
	if err == nil && key != "" {
		u.removeCover(ctx, key)
	}
	return err
}

func (u *Usecase) removeCover(ctx context.Context, key string) {
	if err := u.blobs.Remove(key); err != nil {
		u.events.Record(ctx, "remove playlist cover", err, map[string]any{"operation": "playlist.cover.remove", "storage_key": key})
	}
}

// WithEvents binds diagnostics at the composition root.
func (u *Usecase) WithEvents(sink events.EventSink) *Usecase {
	u.events = sink
	return u
}

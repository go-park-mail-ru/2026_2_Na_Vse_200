package profile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"uuid"

	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/events"
	"2026_2_Na_Vse_200/pkg/validation"
)

const MaxAvatarBytes = models.MaxAvatarBytes

type ProfileUpdateInput = models.ProfileUpdateInput

type ProfileRepository interface {
	// UpdateProfile меняет имя; email должен совпадать с текущим и не изменяется.
	UpdateProfile(ctx context.Context, id models.UserID, email, displayName string) (models.User, error)
	SetAvatar(ctx context.Context, id models.UserID, fileID models.MediaFileID) (models.User, error)
	// SaveAvatar атомарно создаёт метаданные и привязывает файл к профилю.
	SaveAvatar(ctx context.Context, id models.UserID, file models.MediaFile) (models.User, error)
}

type ProfileBlobStore interface {
	Save(key string, r io.Reader) error
	Remove(key string) error
}

type ProfileUsecase struct {
	events      events.EventSink
	readProfile func(context.Context, models.UserID) (models.User, error)
	profiles    ProfileRepository
	blobs       ProfileBlobStore
}

func NewProfileUsecase(
	readProfile func(context.Context, models.UserID) (models.User, error),
	profiles ProfileRepository,
	blobs ProfileBlobStore,
) *ProfileUsecase {
	return &ProfileUsecase{readProfile: readProfile, profiles: profiles, blobs: blobs}
}

// WithEvents configures diagnostics during service assembly.
func (u *ProfileUsecase) WithEvents(sink events.EventSink) *ProfileUsecase {
	u.events = sink
	return u
}

func (u *ProfileUsecase) Get(ctx context.Context, sessionUserID, requestedID models.UserID) (models.User, error) {
	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "profile.get"})

	if err := EnsureOwner(sessionUserID, requestedID); err != nil {
		u.events.Record(ctx, "profile.Get: доступ запрещён", nil, map[string]any{"session_user_id": string(sessionUserID)})
		return models.User{}, err
	}

	user, err := u.readProfile(ctx, sessionUserID)
	if errors.Is(err, models.ErrUserNotFound) {
		u.events.Record(ctx, "profile.Get: пользователь не найден", nil, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, models.ErrUnauthorized
	}
	if err != nil {
		u.events.Record(ctx, "profile.Get: чтение пользователя", err, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, fmt.Errorf("find user: %w", err)
	}
	u.events.Record(ctx, "profile.Get: успех", nil, map[string]any{"profile_user_id": string(user.ID)})
	return user, nil
}

func (u *ProfileUsecase) Update(ctx context.Context, sessionUserID, requestedID models.UserID, in ProfileUpdateInput) (models.User, error) {
	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "profile.update"})

	if err := EnsureOwner(sessionUserID, requestedID); err != nil {
		u.events.Record(ctx, "profile.Update: доступ запрещён", nil, map[string]any{"session_user_id": string(sessionUserID)})
		return models.User{}, err
	}

	form := validation.ProfileUpdate(validation.ProfileUpdateInput(in))
	if len(form.Fields) > 0 {
		u.events.Record(ctx, "profile.Update: ошибка валидации", nil, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, &models.ValidationError{Fields: form.Fields}
	}

	current, err := u.Get(ctx, sessionUserID, requestedID)
	if err != nil {
		return models.User{}, err
	}
	if form.Email != current.Email {
		return models.User{}, &models.ValidationError{Fields: map[string]string{"email": "Используйте смену email с подтверждением текущего пароля"}}
	}

	user, err := u.profiles.UpdateProfile(ctx, sessionUserID, form.Email, form.DisplayName)
	if errors.Is(err, models.ErrEmailTaken) {
		u.events.Record(ctx, "profile.Update: email занят", nil, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, models.ErrEmailTaken
	}
	if errors.Is(err, models.ErrUserNotFound) {
		u.events.Record(ctx, "profile.Update: пользователь не найден", nil, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, models.ErrUnauthorized
	}
	if err != nil {
		u.events.Record(ctx, "profile.Update: обновление профиля", err, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, fmt.Errorf("update profile: %w", err)
	}
	u.events.Record(ctx, "profile.Update: успех", nil, map[string]any{"profile_user_id": string(user.ID)})
	return user, nil
}

func (u *ProfileUsecase) UploadAvatar(ctx context.Context, sessionUserID, requestedID models.UserID, mimeType string, size int64, body io.Reader) (models.User, error) {
	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "profile.upload_avatar"})

	if err := EnsureOwner(sessionUserID, requestedID); err != nil {
		u.events.Record(ctx, "profile.UploadAvatar: доступ запрещён", nil, map[string]any{"session_user_id": string(sessionUserID)})
		return models.User{}, err
	}
	if size <= 0 || size > MaxAvatarBytes {
		u.events.Record(ctx, "profile.UploadAvatar: некорректный размер", nil, map[string]any{"size": size})
		return models.User{}, models.ErrInvalidAvatar
	}

	ext, err := avatarExtension(mimeType)
	if err != nil {
		u.events.Record(ctx, "profile.UploadAvatar: некорректный тип файла", nil, map[string]any{"mime_type": mimeType})
		return models.User{}, err
	}

	key := path.Join("images", "avatars", uuid.New().String()+"."+ext)
	if err := u.blobs.Save(key, io.LimitReader(body, size+1)); err != nil {
		u.events.Record(ctx, "profile.UploadAvatar: сохранение файла", err, map[string]any{"key": key})
		return models.User{}, fmt.Errorf("save avatar: %w", err)
	}
	u.events.Record(ctx, "profile.UploadAvatar: файл сохранён", nil, map[string]any{"key": key})

	user, err := u.profiles.SaveAvatar(ctx, sessionUserID, models.MediaFile{
		StorageKey: key,
		MIMEType:   mimeType,
		ByteSize:   size,
	})
	if err != nil {
		if removeErr := u.blobs.Remove(key); removeErr != nil {
			u.events.Record(ctx, "не удалось удалить файл после ошибки сохранения аватара", removeErr, map[string]any{"key": key})
		}
	}
	if errors.Is(err, models.ErrUserNotFound) {
		u.events.Record(ctx, "profile.UploadAvatar: пользователь не найден", nil, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, models.ErrUnauthorized
	}
	if err != nil {
		u.events.Record(ctx, "profile.UploadAvatar: установка аватара", err, map[string]any{"profile_user_id": string(sessionUserID)})
		return models.User{}, fmt.Errorf("set avatar: %w", err)
	}
	u.events.Record(ctx, "profile.UploadAvatar: успех", nil, map[string]any{"profile_user_id": string(user.ID)})
	return user, nil
}

// EnsureOwner checks access before validation or storage, including direct usecase calls.
func EnsureOwner(sessionUserID, requestedID models.UserID) error {
	if sessionUserID != requestedID {
		return models.ErrForbidden
	}
	return nil
}

func avatarExtension(mimeType string) (string, error) {
	switch mimeType {
	case "image/jpeg":
		return "jpg", nil
	case "image/png":
		return "png", nil
	case "image/webp":
		return "webp", nil
	default:
		return "", models.ErrInvalidAvatar
	}
}

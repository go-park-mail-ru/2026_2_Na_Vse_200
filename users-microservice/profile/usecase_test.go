package profile

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"2026_2_Na_Vse_200/pkg/models"
)

type userRepoStub struct {
	user   models.User
	err    error
	calls  int
	failOn bool
}

func (s *userRepoStub) Create(context.Context, models.User) (models.User, error) {
	return models.User{}, nil
}
func (s *userRepoStub) GetByEmail(context.Context, string) (models.User, error) {
	return models.User{}, nil
}
func (s *userRepoStub) GetByID(_ context.Context, id models.UserID) (models.User, error) {
	s.calls++
	if s.failOn {
		return models.User{}, s.err
	}
	user := s.user
	user.ID = id
	return user, s.err
}

type profileRepoStub struct {
	media *mediaRepoStub
	user  userRepoStub
}

func (s *profileRepoStub) UpdateProfile(_ context.Context, id models.UserID, email, displayName string) (models.User, error) {
	if s.user.failOn {
		return models.User{}, s.user.err
	}
	user := s.user.user
	user.ID = id
	user.Email = email
	user.DisplayName = displayName
	return user, nil
}

func (s *profileRepoStub) SetAvatar(_ context.Context, id models.UserID, fileID models.MediaFileID) (models.User, error) {
	if s.user.failOn {
		return models.User{}, s.user.err
	}
	user := s.user.user
	user.ID = id
	user.AvatarFileID = &fileID
	return user, nil
}

type mediaRepoStub struct {
	file models.MediaFile
	err  error
}

func (s *mediaRepoStub) Create(_ context.Context, file models.MediaFile) (models.MediaFile, error) {
	if s.err != nil {
		return models.MediaFile{}, s.err
	}
	file.ID = "33333333-3333-3333-3333-333333333333"
	s.file = file
	return file, nil
}

func (s *mediaRepoStub) GetByID(context.Context, models.MediaFileID) (models.MediaFile, error) {
	return s.file, nil
}

type blobStub struct {
	saved   map[string]string
	removed []string
	err     error
}

func (s *blobStub) Save(key string, r io.Reader) error {
	if s.err != nil {
		return s.err
	}
	if s.saved == nil {
		s.saved = map[string]string{}
	}
	data, _ := io.ReadAll(r)
	s.saved[key] = string(data)
	return nil
}

func (s *blobStub) Remove(key string) error {
	s.removed = append(s.removed, key)
	return nil
}

func TestGet(t *testing.T) {
	owner := models.UserID("11111111-1111-1111-1111-111111111111")
	other := models.UserID("22222222-2222-2222-2222-222222222222")
	avatar := models.MediaFileID("44444444-4444-4444-4444-444444444444")
	users := &userRepoStub{user: models.User{Email: "andrey@example.com", DisplayName: "Андрей", AvatarFileID: &avatar}}
	uc := NewProfileUsecase(users.GetByID, &profileRepoStub{user: *users}, &blobStub{})

	t.Run("чужой id", func(t *testing.T) {
		_, err := uc.Get(context.Background(), owner, other)
		if !errors.Is(err, models.ErrForbidden) || users.calls != 0 {
			t.Fatalf("err=%v calls=%d", err, users.calls)
		}
	})

	t.Run("владелец", func(t *testing.T) {
		got, err := uc.Get(context.Background(), owner, owner)
		if err != nil {
			t.Fatalf("err=%v", err)
		}
		if got.AvatarFileID == nil || *got.AvatarFileID != avatar {
			t.Fatalf("avatar_file_id=%v", got.AvatarFileID)
		}
	})
}

func TestUpdate(t *testing.T) {
	owner := models.UserID("11111111-1111-1111-1111-111111111111")
	users := &userRepoStub{user: models.User{Email: "old@example.com", DisplayName: "Старое"}}
	uc := NewProfileUsecase(users.GetByID, &profileRepoStub{user: *users}, &blobStub{})

	got, err := uc.Update(context.Background(), owner, owner, ProfileUpdateInput{
		Email: "Old@Example.com", DisplayName: "Андрей",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if got.Email != "old@example.com" || got.DisplayName != "Андрей" {
		t.Fatalf("got=%+v", got)
	}
}

func TestUploadAvatar(t *testing.T) {
	owner := models.UserID("11111111-1111-1111-1111-111111111111")
	users := &userRepoStub{user: models.User{Email: "a@b.co", DisplayName: "A"}}
	media := &mediaRepoStub{}
	blobs := &blobStub{}
	uc := NewProfileUsecase(users.GetByID, &profileRepoStub{user: *users, media: media}, blobs)

	pngHeader := append([]byte{
		0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	}, bytes.Repeat([]byte{0}, 16)...)
	got, err := uc.UploadAvatar(context.Background(), owner, owner, "image/png", int64(len(pngHeader)), bytes.NewReader(pngHeader))
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if got.AvatarFileID == nil || *got.AvatarFileID == "" {
		t.Fatalf("avatar not set: %+v", got)
	}
	if len(blobs.saved) != 1 {
		t.Fatalf("saved=%v", blobs.saved)
	}
	if !strings.HasPrefix(media.file.StorageKey, "images/avatars/") {
		t.Fatalf("key=%q", media.file.StorageKey)
	}
}

func TestAvatarExtension(t *testing.T) {
	for mime, want := range map[string]string{"image/png": "png", "image/jpeg": "jpg", "image/webp": "webp"} {
		if got, err := avatarExtension(mime); err != nil || got != want {
			t.Fatalf("extension for %s = %q, err=%v", mime, got, err)
		}
	}
	if _, err := avatarExtension("text/plain"); !errors.Is(err, models.ErrInvalidAvatar) {
		t.Fatalf("err=%v", err)
	}
}

// TestGetErrors проверяет ошибки чтения пользователя.
func TestGetErrors(t *testing.T) {
	dbErr := errors.New("db unavailable")
	for _, want := range []error{models.ErrUserNotFound, dbErr} {
		users := &userRepoStub{err: want}
		uc := NewProfileUsecase(users.GetByID, nil, nil)
		_, err := uc.Get(context.Background(), "user-1", "user-1")
		if errors.Is(want, models.ErrUserNotFound) {
			want = models.ErrUnauthorized
		}
		if !errors.Is(err, want) {
			t.Fatalf("ошибка = %v, ожидалась %v", err, want)
		}
	}
}

// TestAvatarSaveErrors проверяет удаление файла при ошибке сохранения аватара.
func TestAvatarSaveErrors(t *testing.T) {
	failure := errors.New("storage unavailable")
	for _, tc := range []struct {
		name                          string
		blobErr, mediaErr, profileErr error
		want                          error
		removed                       int
	}{
		{"сохранение файла", failure, nil, nil, failure, 0},
		{"запись метаданных", nil, failure, nil, failure, 1},
		{"привязка аватара", nil, nil, failure, failure, 1},
		{"пользователь удалён", nil, nil, models.ErrUserNotFound, models.ErrUnauthorized, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			blobs := &blobStub{err: tc.blobErr}
			media := &mediaRepoStub{err: tc.mediaErr}
			profiles := &profileRepoStub{media: media, user: userRepoStub{failOn: tc.profileErr != nil, err: tc.profileErr}}
			uc := NewProfileUsecase(nil, profiles, blobs)
			_, err := uc.UploadAvatar(context.Background(), "user-1", "user-1", "image/png", 3, strings.NewReader("png"))
			if !errors.Is(err, tc.want) {
				t.Fatalf("ошибка = %v, ожидалась %v", err, tc.want)
			}
			if len(blobs.removed) != tc.removed {
				t.Fatalf("удалено файлов = %d, ожидалось %d", len(blobs.removed), tc.removed)
			}
			if tc.removed > 0 {
				if _, ok := blobs.saved[blobs.removed[0]]; !ok {
					t.Errorf("удалён другой файл: %q", blobs.removed[0])
				}
			}
		})
	}
}

// TestAvatarValidation проверяет размер и тип аватара до записи файла.
func TestAvatarValidation(t *testing.T) {
	for _, tc := range []struct {
		name, mime string
		size       int64
	}{
		{"пустой файл", "image/png", 0},
		{"слишком большой", "image/png", MaxAvatarBytes + 1},
		{"не изображение", "text/plain", 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uc := NewProfileUsecase(nil, nil, nil)
			_, err := uc.UploadAvatar(context.Background(), "user-1", "user-1", tc.mime, tc.size, strings.NewReader("abc"))
			if !errors.Is(err, models.ErrInvalidAvatar) {
				t.Fatalf("ошибка = %v, ожидалась ErrInvalidAvatar", err)
			}
		})
	}
}

func (s *profileRepoStub) SaveAvatar(ctx context.Context, id models.UserID, file models.MediaFile) (models.User, error) {
	saved, err := s.media.Create(ctx, file)
	if err != nil {
		return models.User{}, err
	}
	return s.SetAvatar(ctx, id, saved.ID)
}

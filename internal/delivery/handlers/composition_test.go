package handlers

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"

	artistusecase "2026_2_Na_Vse_200/artist-microservice/artist"
	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/handlers/media"
	authusecase "2026_2_Na_Vse_200/internal/usecase/auth"
	catalogusecase "2026_2_Na_Vse_200/internal/usecase/catalog"
	"2026_2_Na_Vse_200/internal/usecase/ports"
	"2026_2_Na_Vse_200/pkg/models"
	profileusecase "2026_2_Na_Vse_200/users-microservice/profile"
)

type repositoryTestDeps struct {
	Users    ports.UserRepository
	Sessions authusecase.Sessions
	Catalog  ports.CatalogRepository
	Artists  artistusecase.ArtistRepository
	Media    ports.MediaRepository
	Blobs    profileBlobStore
	Hasher   ports.PasswordHasher
}

type profileBlobStore interface {
	Save(key string, r io.Reader) error
	Remove(key string) error
	Open(key string) (*os.File, error)
}

type memoryBlobs struct {
	files map[string][]byte
}

func (s *memoryBlobs) Save(key string, r io.Reader) error {
	if s.files == nil {
		s.files = map[string][]byte{}
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	s.files[key] = data
	return nil
}

func (s *memoryBlobs) Remove(key string) error {
	delete(s.files, key)
	return nil
}

func (s *memoryBlobs) Open(string) (*os.File, error) {
	return nil, os.ErrNotExist
}

type memoryMedia struct {
	files map[models.MediaFileID]models.MediaFile
}

func (s *memoryMedia) Create(_ context.Context, file models.MediaFile) (models.MediaFile, error) {
	if s.files == nil {
		s.files = map[models.MediaFileID]models.MediaFile{}
	}
	file.ID = models.MediaFileID("55555555-5555-5555-5555-555555555555")
	s.files[file.ID] = file
	return file, nil
}

func (s *memoryMedia) GetByID(_ context.Context, id models.MediaFileID) (models.MediaFile, error) {
	file, ok := s.files[id]
	if !ok {
		return models.MediaFile{}, models.ErrMediaFileNotFound
	}
	return file, nil
}

func newRepositoryTestAPI(cfg *config.Config, deps *repositoryTestDeps) *API {
	artists := deps.Artists
	if artists == nil {
		artists = artistRepoStub{}
	}
	mediaRepo := deps.Media
	if mediaRepo == nil {
		mediaRepo = &memoryMedia{}
	}
	blobs := deps.Blobs
	if blobs == nil {
		blobs = &memoryBlobs{}
	}

	var profiles profileusecase.ProfileRepository
	if value, ok := deps.Users.(profileusecase.ProfileRepository); ok {
		profiles = value
	}

	checkAccess := func(ctx context.Context, id models.SessionID, target models.UserID) error {
		session, err := deps.Sessions.GetSession(ctx, id)
		if err != nil {
			return err
		}
		if session.UserID != target {
			return models.ErrForbidden
		}
		return nil
	}
	apiDeps := &Deps{
		Auth:               authusecase.NewAuthUsecase(deps.Users, deps.Sessions, deps.Hasher),
		CheckProfileAccess: checkAccess,
		Catalog:            catalogusecase.New(deps.Catalog),
		Artist:             artistusecase.NewArtistUsecase(artists),
		Media:              media.NewMediaHandler(catalogusecase.NewLibrary(nil, nil, mediaRepo), blobs),
	}
	if profiles != nil {
		apiDeps.Profile = localProfileService{deps.Sessions, profileusecase.NewProfileUsecase(deps.Users.GetByID, profiles, blobs)}
	}
	return New(cfg, apiDeps)
}

type localProfileService struct {
	sessions authusecase.Sessions
	profiles *profileusecase.ProfileUsecase
}

func (s localProfileService) Get(ctx context.Context, sid models.SessionID, target models.UserID) (models.User, error) {
	session, err := s.sessions.GetSession(ctx, sid)
	if err != nil {
		return models.User{}, err
	}
	return s.profiles.Get(ctx, session.UserID, target)
}

func (s localProfileService) Update(ctx context.Context, sid models.SessionID, target models.UserID, input profileusecase.ProfileUpdateInput) (models.User, error) {
	session, err := s.sessions.GetSession(ctx, sid)
	if err != nil {
		return models.User{}, err
	}
	return s.profiles.Update(ctx, session.UserID, target, input)
}

func (s localProfileService) UploadAvatar(ctx context.Context, sid models.SessionID, target models.UserID, image []byte) (models.User, error) {
	session, err := s.sessions.GetSession(ctx, sid)
	if err != nil {
		return models.User{}, err
	}
	mime := http.DetectContentType(image)
	return s.profiles.UploadAvatar(ctx, session.UserID, target, mime, int64(len(image)), bytes.NewReader(image))
}

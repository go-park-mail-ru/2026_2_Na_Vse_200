package usersrpc

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/storage"
	"2026_2_Na_Vse_200/internal/usecase/ports/mocks"
	"2026_2_Na_Vse_200/internal/usecase/profile"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"go.uber.org/mock/gomock"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

func TestUsersProfileRPC(t *testing.T) {
	const avatarID = "22222222-2222-4222-8222-222222222222"
	user := models.User{
		ID:          "11111111-1111-4111-8111-111111111111",
		Email:       "listener@example.com",
		DisplayName: "Слушатель",
		CreatedAt:   time.Date(2026, time.November, 25, 12, 0, 0, 0, time.UTC),
	}
	var avatar bytes.Buffer
	if err := png.Encode(&avatar, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	mediaRoot := t.TempDir()
	blobs, err := storage.NewLocal(mediaRoot)
	if err != nil {
		t.Fatal(err)
	}
	users := mocks.NewMockUserRepository(gomock.NewController(t))
	users.EXPECT().GetByID(gomock.Any(), user.ID).Return(user, nil).Times(3)
	profiles := profileRepositoryStub{
		update: func(id models.UserID, email, name string) (models.User, error) {
			if id != user.ID || email != user.Email || name != "Новое имя" {
				t.Errorf("unexpected profile update: %q, %q, %q", id, email, name)
			}
			updated := user
			updated.DisplayName = name
			return updated, nil
		},
		saveAvatar: func(id models.UserID, file models.MediaFile) (models.User, error) {
			if id != user.ID || file.MIMEType != "image/png" || file.ByteSize != int64(avatar.Len()) ||
				!strings.HasPrefix(file.StorageKey, "images/avatars/") || !strings.HasSuffix(file.StorageKey, ".png") {
				t.Errorf("unexpected avatar metadata: user %q, file %+v", id, file)
			}
			data, err := os.ReadFile(filepath.Join(mediaRoot, filepath.FromSlash(file.StorageKey)))
			if err != nil {
				return models.User{}, err
			}
			if !bytes.Equal(data, avatar.Bytes()) {
				t.Error("stored image differs from the uploaded image")
			}
			updated := user
			fileID := models.MediaFileID(avatarID)
			updated.AvatarFileID = &fileID
			return updated, nil
		},
	}
	auth := sessionClientFunc(func(_ context.Context, req *authv1.SessionRequest) (*authv1.Session, error) {
		if req.GetSessionId() != "session" {
			return nil, status.Error(codes.Unauthenticated, "unexpected session ID")
		}
		return &authv1.Session{UserId: string(user.ID)}, nil
	})
	server := NewServer(profile.NewProfileUsecase(users.GetByID, profiles, blobs), auth)
	client := newTestUsersClient(t, server)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	target := &usersv1.ProfileRequest{SessionId: "session", UserId: string(user.ID)}

	got, err := client.GetProfile(ctx, target)
	if err != nil {
		t.Fatalf("GetProfile: %v", err)
	}
	if got.GetId() != string(user.ID) || got.GetEmail() != user.Email ||
		got.GetDisplayName() != user.DisplayName || !got.GetCreatedAt().AsTime().Equal(user.CreatedAt) {
		t.Errorf("unexpected profile: %v", got)
	}

	got, err = client.UpdateProfile(ctx, &usersv1.UpdateProfileRequest{
		Target: target, Email: user.Email, DisplayName: " Новое имя ",
	})
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if got.GetDisplayName() != "Новое имя" || got.GetEmail() != user.Email {
		t.Errorf("unexpected updated profile: %v", got)
	}

	_, err = client.UpdateProfile(ctx, &usersv1.UpdateProfileRequest{
		Target: target, Email: "other@example.com", DisplayName: "Новое имя",
	})
	checkProfileFieldError(t, err, "email")

	got, err = client.UploadAvatar(ctx, &usersv1.UploadAvatarRequest{Target: target, Image: avatar.Bytes()})
	if err != nil {
		t.Fatalf("UploadAvatar: %v", err)
	}
	if want := "/api/v1/media/" + avatarID; got.GetAvatarUrl() != want {
		t.Errorf("avatar URL = %q, want %q", got.GetAvatarUrl(), want)
	}
	if got.GetAvatarFileId() != avatarID {
		t.Errorf("avatar file ID = %q, want %q", got.GetAvatarFileId(), avatarID)
	}

	_, err = client.UploadAvatar(ctx, &usersv1.UploadAvatarRequest{Target: target, Image: []byte("not an image")})
	checkProfileFieldError(t, err, "avatar")
}

func newTestUsersClient(t *testing.T, service usersv1.UsersServiceServer) usersv1.UsersServiceClient {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	usersv1.RegisterUsersServiceServer(server, service)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient(
		"passthrough:///users-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return usersv1.NewUsersServiceClient(conn)
}

func checkProfileFieldError(t *testing.T, err error, field string) {
	t.Helper()
	failure := status.Convert(err)
	if failure.Code() != codes.InvalidArgument {
		t.Fatalf("error = %v, want InvalidArgument for %s", err, field)
	}
	details := failure.Details()
	if len(details) != 1 {
		t.Fatalf("error details = %v, want one BadRequest", details)
	}
	badRequest, ok := details[0].(*errdetails.BadRequest)
	if !ok {
		t.Fatalf("error detail = %T, want BadRequest", details[0])
	}
	violations := badRequest.GetFieldViolations()
	if len(violations) != 1 || violations[0].GetField() != field || violations[0].GetDescription() == "" {
		t.Errorf("violations = %v, want a message for %s", violations, field)
	}
}

type profileRepositoryStub struct {
	update     func(models.UserID, string, string) (models.User, error)
	saveAvatar func(models.UserID, models.MediaFile) (models.User, error)
}

func (s profileRepositoryStub) UpdateProfile(_ context.Context, id models.UserID, email, name string) (models.User, error) {
	return s.update(id, email, name)
}

func (s profileRepositoryStub) SetAvatar(context.Context, models.UserID, models.MediaFileID) (models.User, error) {
	return models.User{}, errors.New("profile avatar must be saved with its metadata")
}

func (s profileRepositoryStub) SaveAvatar(_ context.Context, id models.UserID, file models.MediaFile) (models.User, error) {
	return s.saveAvatar(id, file)
}

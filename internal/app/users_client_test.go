package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/ports/mocks"
	"2026_2_Na_Vse_200/internal/usecase/profile"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"2026_2_Na_Vse_200/users-microservice/usersrpc"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"
)

const (
	_usersTestID      = models.UserID("11111111-1111-4111-8111-111111111111")
	_usersTestSession = models.SessionID("profile-test-session")
)

func TestUsersClientReadProfile(t *testing.T) {
	user := usersTestProfile()
	users := mocks.NewMockUserRepository(gomock.NewController(t))
	users.EXPECT().GetByID(gomock.Any(), user.ID).Return(user, nil)
	client := newTestUsersClient(t, profile.NewProfileUsecase(users, nil, nil), codes.OK)

	got, err := client.Get(usersTestContext(t), user.ID, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	checkUsersProfile(t, got, user)
}

func TestUsersClientUpdateProfile(t *testing.T) {
	user := usersTestProfile()
	users := mocks.NewMockUserRepository(gomock.NewController(t))
	users.EXPECT().GetByID(gomock.Any(), user.ID).Return(user, nil)
	profiles := profileWriterStub{
		update: func(id models.UserID, email, name string) (models.User, error) {
			if id != user.ID || email != user.Email || name != "Updated Name" {
				t.Errorf("unexpected profile update: %q, %q, %q", id, email, name)
			}
			updated := user
			updated.DisplayName = name
			return updated, nil
		},
	}
	service := profile.NewProfileUsecase(users, profiles, nil)
	client := newTestUsersClient(t, service, codes.OK)
	input := profile.ProfileUpdateInput{Email: user.Email, DisplayName: "Updated Name"}
	got, err := client.Update(usersTestContext(t), user.ID, user.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	want := user
	want.DisplayName = input.DisplayName
	checkUsersProfile(t, got, want)
}

func TestUsersClientUploadAvatar(t *testing.T) {
	fileID := models.MediaFileID("avatar-1")
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	user := usersTestProfile()
	profiles := profileWriterStub{
		avatar: func(id models.UserID, file models.MediaFile) (models.User, error) {
			if id != user.ID || file.MIMEType != "image/png" || file.ByteSize != int64(body.Len()) {
				t.Errorf("unexpected avatar owner or metadata: %q %+v", id, file)
			}
			if !strings.HasPrefix(file.StorageKey, "images/avatars/") ||
				!strings.HasSuffix(file.StorageKey, ".png") {
				t.Errorf("unexpected avatar storage key: %q", file.StorageKey)
			}
			result := user
			result.AvatarFileID = &fileID
			return result, nil
		},
	}
	blobs := profileBlobStub{save: func(_ string, r io.Reader) error {
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, body.Bytes()) {
			t.Error("avatar bytes changed during upload")
		}
		return nil
	}}
	client := newTestUsersClient(t, profile.NewProfileUsecase(nil, profiles, blobs), codes.OK)
	got, err := client.UploadAvatar(
		usersTestContext(t), user.ID, user.ID, "image/png",
		int64(body.Len()), bytes.NewReader(body.Bytes()),
	)
	if err != nil {
		t.Fatal(err)
	}
	user.AvatarURL = "/api/v1/media/" + string(fileID)
	checkUsersProfile(t, got, user)
}

func TestUsersClientReadProfileErrors(t *testing.T) {
	tests := []struct {
		name         string
		giveAuthCode codes.Code
		wantErr      error
	}{
		{
			name:         "invalid session",
			giveAuthCode: codes.Unauthenticated,
			wantErr:      models.ErrUnauthorized,
		},
		{
			name:         "wrong owner",
			giveAuthCode: codes.PermissionDenied,
			wantErr:      models.ErrForbidden,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestUsersClient(t, nil, tt.giveAuthCode)
			_, err := client.Get(usersTestContext(t), _usersTestID, _usersTestID)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Get error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestUsersClientReadStorageFailure(t *testing.T) {
	users := mocks.NewMockUserRepository(gomock.NewController(t))
	users.EXPECT().GetByID(gomock.Any(), _usersTestID).
		Return(models.User{}, errors.New("database unavailable"))
	client := newTestUsersClient(t, profile.NewProfileUsecase(users, nil, nil), codes.OK)
	_, err := client.Get(usersTestContext(t), _usersTestID, _usersTestID)
	if status.Code(err) != codes.Internal {
		t.Fatalf("Get error = %v, want Internal", err)
	}
}

func TestUsersClientUpdateConflictingEmail(t *testing.T) {
	user := usersTestProfile()
	users := mocks.NewMockUserRepository(gomock.NewController(t))
	users.EXPECT().GetByID(gomock.Any(), user.ID).Return(user, nil)
	profiles := profileWriterStub{
		update: func(models.UserID, string, string) (models.User, error) {
			return models.User{}, models.ErrEmailTaken
		},
	}
	client := newTestUsersClient(t, profile.NewProfileUsecase(users, profiles, nil), codes.OK)
	input := profile.ProfileUpdateInput{Email: user.Email, DisplayName: "Updated Name"}
	_, err := client.Update(usersTestContext(t), user.ID, user.ID, input)
	if !errors.Is(err, models.ErrEmailTaken) {
		t.Fatalf("Update error = %v, want %v", err, models.ErrEmailTaken)
	}
}

func TestUsersClientUpdateValidationFields(t *testing.T) {
	service := profile.NewProfileUsecase(nil, nil, nil)
	client := newTestUsersClient(t, service, codes.OK)
	input := profile.ProfileUpdateInput{Email: "invalid email", DisplayName: "Updated Name"}
	_, err := client.Update(usersTestContext(t), _usersTestID, _usersTestID, input)
	checkUsersValidation(t, err, "email")
}

func TestUsersClientUploadInvalidMedia(t *testing.T) {
	client := newTestUsersClient(t, nil, codes.OK)
	body := strings.NewReader("plain text")
	_, err := client.UploadAvatar(
		usersTestContext(t), _usersTestID, _usersTestID, "image/png", body.Size(), body,
	)
	checkUsersValidation(t, err, "avatar")
}

func TestUsersClientRejectsInvalidUploadBeforeRPC(t *testing.T) {
	readErr := errors.New("failed to read upload")
	tests := []struct {
		name     string
		giveSize int64
		giveBody io.Reader
		wantErr  error
	}{
		{
			name:     "empty upload",
			giveBody: strings.NewReader(""),
			wantErr:  models.ErrInvalidAvatar,
		},
		{
			name:     "size limit",
			giveSize: profile.MaxAvatarBytes + 1,
			giveBody: strings.NewReader("large"),
			wantErr:  models.ErrInvalidAvatar,
		},
		{
			name:     "shorter than declared",
			giveSize: 5,
			giveBody: strings.NewReader("123"),
			wantErr:  models.ErrInvalidAvatar,
		},
		{
			name:     "longer than declared",
			giveSize: 2,
			giveBody: strings.NewReader("123"),
			wantErr:  models.ErrInvalidAvatar,
		},
		{
			name:     "reader error",
			giveSize: 1,
			giveBody: iotest.ErrReader(readErr),
			wantErr:  readErr,
		},
	}
	var client usersClient
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := client.UploadAvatar(
				t.Context(), _usersTestID, _usersTestID, "image/png", tt.giveSize, tt.giveBody,
			)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("UploadAvatar error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestUsersClientRejectsMissingProfileTimestamp(t *testing.T) {
	_, err := decodeProfile(&usersv1.Profile{Id: string(_usersTestID)}, nil)
	if err == nil {
		t.Fatal("profile without a creation timestamp was accepted")
	}
}

func checkUsersValidation(t *testing.T, err error, wantField string) {
	t.Helper()
	var validation *models.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("error = %v, want a validation error", err)
	}
	if validation.Fields[wantField] == "" {
		t.Fatalf("validation fields = %v, want %q", validation.Fields, wantField)
	}
}

func checkUsersProfile(t *testing.T, got, want models.User) {
	t.Helper()
	if got.ID != want.ID || got.Email != want.Email || got.DisplayName != want.DisplayName ||
		got.AvatarURL != want.AvatarURL || !got.CreatedAt.Equal(want.CreatedAt) {
		t.Fatalf("profile = %+v, want %+v", got, want)
	}
}

func usersTestProfile() models.User {
	return models.User{
		ID:          _usersTestID,
		Email:       "user@example.com",
		DisplayName: "First Name",
		CreatedAt:   time.Date(2026, time.November, 1, 2, 3, 4, 0, time.UTC),
	}
}

func usersTestContext(t *testing.T) context.Context {
	t.Helper()
	sessions := middleware.WithAuth("session_id",
		func(_ context.Context, id models.SessionID) (models.Session, error) {
			return models.Session{ID: id, UserID: _usersTestID}, nil
		},
	)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: string(_usersTestSession)})
	var ctx context.Context
	next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { ctx = r.Context() })
	sessions(next).ServeHTTP(httptest.NewRecorder(), req)
	if ctx == nil {
		t.Fatal("authorization middleware did not attach the test session")
	}
	return ctx
}

func newTestUsersClient(
	t *testing.T,
	service *profile.ProfileUsecase,
	authCode codes.Code,
) *usersClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	auth := usersAuthorizerStub{t: t, code: authCode}
	usersv1.RegisterUsersServiceServer(server, usersrpc.NewServer(service, auth))
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		if err := <-served; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("serve Users RPC: %v", err)
		}
	})
	conn, err := usersv1.Dial("passthrough:///users-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithUnaryInterceptor(withRPCTimeout),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Errorf("close Users RPC connection: %v", err)
		}
	})
	return newUsersClient(conn)
}

type usersAuthorizerStub struct {
	t    *testing.T
	code codes.Code
}

func (s usersAuthorizerStub) CheckProfileAccess(
	_ context.Context,
	req *authv1.CheckProfileAccessRequest,
	_ ...grpc.CallOption,
) (*emptypb.Empty, error) {
	if req.GetSessionId() != string(_usersTestSession) ||
		req.GetTargetUserId() != string(_usersTestID) {
		s.t.Errorf("unexpected Auth access check: %v", req)
	}
	if s.code != codes.OK {
		return nil, status.Error(s.code, "Auth denied access")
	}
	return &emptypb.Empty{}, nil
}

type profileWriterStub struct {
	update func(models.UserID, string, string) (models.User, error)
	avatar func(models.UserID, models.MediaFile) (models.User, error)
}

func (s profileWriterStub) UpdateProfile(
	_ context.Context,
	id models.UserID,
	email string,
	name string,
) (models.User, error) {
	return s.update(id, email, name)
}

func (s profileWriterStub) SetAvatar(
	context.Context,
	models.UserID,
	models.MediaFileID,
) (models.User, error) {
	return models.User{}, errors.New("unexpected SetAvatar call")
}

func (s profileWriterStub) SaveAvatar(
	_ context.Context,
	id models.UserID,
	file models.MediaFile,
) (models.User, error) {
	return s.avatar(id, file)
}

type profileBlobStub struct {
	save func(string, io.Reader) error
}

func (s profileBlobStub) Save(key string, r io.Reader) error { return s.save(key, r) }

func (profileBlobStub) Remove(string) error { return errors.New("unexpected blob removal") }

package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/ports/mocks"
	"2026_2_Na_Vse_200/internal/usecase/profile"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"2026_2_Na_Vse_200/users-microservice/usersrpc"
	"github.com/rs/zerolog"
	"go.uber.org/mock/gomock"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type profileTestAuthServer struct {
	authv1.UnimplementedAuthServiceServer
	owner   models.UserID
	lookups atomic.Int32
}

func (s *profileTestAuthServer) GetSession(_ context.Context, req *authv1.SessionRequest) (*authv1.Session, error) {
	s.lookups.Add(1)
	switch req.GetSessionId() {
	case "valid-session":
		return &authv1.Session{UserId: string(s.owner)}, nil
	case "unavailable":
		return nil, status.Error(codes.Unavailable, "auth unavailable")
	case "timeout":
		return nil, status.Error(codes.DeadlineExceeded, "auth timed out")
	default:
		return nil, status.Error(codes.Unauthenticated, "invalid session")
	}
}

func TestProfileHTTPChecksSessionOnce(t *testing.T) {
	const owner = models.UserID("11111111-1111-4111-8111-111111111111")
	const other = models.UserID("22222222-2222-4222-8222-222222222222")
	avatar := models.MediaFileID("33333333-3333-4333-8333-333333333333")
	auth := &profileTestAuthServer{owner: owner}
	users := mocks.NewMockUserRepository(gomock.NewController(t))
	users.EXPECT().GetByID(gomock.Any(), owner).Return(models.User{
		ID: owner, Email: "listener@example.com", DisplayName: "Слушатель", CreatedAt: time.Now(), AvatarFileID: &avatar,
	}, nil).Times(1)

	listener := bufconn.Listen(1 << 20)
	t.Cleanup(func() { _ = listener.Close() })
	conn, err := grpc.NewClient("passthrough:///profile-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	server := grpc.NewServer()
	t.Cleanup(server.Stop)
	authv1.RegisterAuthServiceServer(server, auth)
	usersv1.RegisterUsersServiceServer(server, usersrpc.NewServer(
		profile.NewProfileUsecase(users.GetByID, nil, nil), authv1.NewAuthServiceClient(conn),
	))
	go func() { _ = server.Serve(listener) }()

	log := zerolog.Nop()
	handler, err := newHandler(t.Context(), config.Config{MediaRoot: t.TempDir()}, nil,
		newAuthClient(conn), nil, newUsersClient(conn), nil, log, middleware.NewHTTPMetrics("profile-test"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name        string
		cookie      string
		target      models.UserID
		wantStatus  int
		wantLookups int32
		wantCode    string
	}{
		{"owner", "valid-session", owner, http.StatusOK, 1, ""},
		{"foreign profile", "valid-session", other, http.StatusForbidden, 1, models.CodeForbidden},
		{"invalid session", "invalid-session", owner, http.StatusUnauthorized, 1, models.CodeUnauthorized},
		{"missing cookie", "", owner, http.StatusUnauthorized, 0, models.CodeUnauthorized},
		{"unavailable", "unavailable", owner, http.StatusServiceUnavailable, 1, models.CodeInternal},
		{"timeout", "timeout", owner, http.StatusGatewayTimeout, 1, models.CodeInternal},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := auth.lookups.Load()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/users/"+string(tt.target), nil)
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "session_id", Value: tt.cookie})
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != tt.wantStatus {
				t.Fatalf("HTTP %d, want %d: %s", response.Code, tt.wantStatus, response.Body)
			}
			if tt.wantCode != "" {
				var body struct {
					Error struct{ Code string }
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.Error.Code != tt.wantCode {
					t.Fatalf("HTTP body = %s, want code %q", response.Body, tt.wantCode)
				}
			}
			if tt.wantStatus == http.StatusOK {
				var body struct {
					AvatarURL string `json:"avatar_url"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.AvatarURL != "/api/v1/media/"+string(avatar) {
					t.Fatalf("HTTP body has wrong avatar URL: %s", response.Body)
				}
			}
			if got := auth.lookups.Load() - before; got != tt.wantLookups {
				t.Errorf("Auth.GetSession calls = %d, want %d", got, tt.wantLookups)
			}
		})
	}
}

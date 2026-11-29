package app

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/internal/models"
	authusecase "2026_2_Na_Vse_200/internal/usecase/auth"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	_testAuthUser    = "user-1"
	_testAuthSession = "session-1"
)

type authRPCStub struct {
	authv1.UnimplementedAuthServiceServer
	expires time.Time
}

func (s authRPCStub) CreateSession(
	_ context.Context,
	req *authv1.CreateSessionRequest,
) (*authv1.Session, error) {
	if req.GetCredentialVersion() != 7 {
		return nil, status.Error(codes.InvalidArgument, "credential version was not forwarded")
	}
	switch req.GetUserId() {
	case _testAuthUser:
		return s.session(), nil
	case "denied":
		return nil, status.Error(codes.Unauthenticated, "expired credentials")
	case "unavailable":
		return nil, status.Error(codes.Unavailable, "auth unavailable")
	default:
		return nil, status.Error(codes.InvalidArgument, "unexpected user")
	}
}

func (s authRPCStub) GetSession(
	_ context.Context,
	req *authv1.SessionRequest,
) (*authv1.Session, error) {
	switch req.GetSessionId() {
	case _testAuthSession:
		return s.session(), nil
	case "invalid-expiry":
		return &authv1.Session{Id: _testAuthSession, UserId: _testAuthUser}, nil
	case "unavailable":
		return nil, status.Error(codes.Unavailable, "auth unavailable")
	default:
		return nil, status.Error(codes.Unauthenticated, "unknown session")
	}
}

func (s authRPCStub) DeleteSession(
	_ context.Context,
	req *authv1.SessionRequest,
) (*emptypb.Empty, error) {
	if req.GetSessionId() != _testAuthSession {
		return nil, status.Error(codes.Unavailable, "auth unavailable")
	}
	return &emptypb.Empty{}, nil
}

func (s authRPCStub) CheckProfileAccess(
	_ context.Context,
	req *authv1.CheckProfileAccessRequest,
) (*emptypb.Empty, error) {
	if req.GetSessionId() == "unavailable" {
		return nil, status.Error(codes.Unavailable, "auth unavailable")
	}
	if req.GetSessionId() != _testAuthSession {
		return nil, status.Error(codes.Unauthenticated, "unknown session")
	}
	if req.GetTargetUserId() != _testAuthUser {
		return nil, status.Error(codes.PermissionDenied, "another user's profile")
	}
	return &emptypb.Empty{}, nil
}

func (s authRPCStub) session() *authv1.Session {
	return &authv1.Session{
		Id:        _testAuthSession,
		UserId:    _testAuthUser,
		ExpiresAt: timestamppb.New(s.expires),
	}
}

func TestAuthClientOverGRPC(t *testing.T) {
	expires := time.Date(2030, time.January, 2, 3, 4, 5, 0, time.UTC)
	listener := bufconn.Listen(1 << 20)
	server := grpc.NewServer()
	authv1.RegisterAuthServiceServer(server, authRPCStub{expires: expires})
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		if err := <-served; err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Errorf("serve Auth RPC: %v", err)
		}
	})

	conn, err := authv1.Dial("passthrough:///auth-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithUnaryInterceptor(withRPCTimeout),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := newAuthClient(conn)

	t.Run("create and get", func(t *testing.T) {
		created, err := client.CreateSession(t.Context(), _testAuthUser, 7)
		if err != nil {
			t.Fatal(err)
		}
		if created.ID != _testAuthSession || created.UserID != _testAuthUser ||
			!created.ExpiresAt.Equal(expires) {
			t.Fatalf("unexpected session: %+v", created)
		}
		got, err := client.GetSession(t.Context(), created.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got != created {
			t.Fatalf("session = %+v, want %+v", got, created)
		}
	})

	t.Run("invalid credentials", func(t *testing.T) {
		_, err := client.CreateSession(t.Context(), "denied", 7)
		if !errors.Is(err, authusecase.ErrInvalidCredentials) {
			t.Fatalf("CreateSession error = %v", err)
		}
	})
	t.Run("missing session", func(t *testing.T) {
		_, err := client.GetSession(t.Context(), "missing")
		if !errors.Is(err, models.ErrSessionNotFound) {
			t.Fatalf("GetSession error = %v", err)
		}
	})
	t.Run("invalid expiration", func(t *testing.T) {
		session, err := client.GetSession(t.Context(), "invalid-expiry")
		if err == nil || session != (models.Session{}) {
			t.Fatalf("invalid expiration returned %+v, error = %v", session, err)
		}
	})

	t.Run("unavailable on create", func(t *testing.T) {
		_, err := client.CreateSession(t.Context(), "unavailable", 7)
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("CreateSession status = %v", err)
		}
	})
	t.Run("unavailable on read", func(t *testing.T) {
		_, err := client.GetSession(t.Context(), "unavailable")
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("GetSession status = %v", err)
		}
	})
	t.Run("delete", func(t *testing.T) {
		if err := client.DeleteSession(t.Context(), _testAuthSession); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("unavailable on delete", func(t *testing.T) {
		err := client.DeleteSession(t.Context(), "unavailable")
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("DeleteSession status = %v", err)
		}
	})

	t.Run("own profile", func(t *testing.T) {
		err := client.CheckProfileAccess(t.Context(), _testAuthSession, _testAuthUser)
		if err != nil {
			t.Fatalf("own profile denied: %v", err)
		}
	})
	t.Run("profile check unavailable", func(t *testing.T) {
		err := client.CheckProfileAccess(t.Context(), "unavailable", _testAuthUser)
		if status.Code(err) != codes.Unavailable {
			t.Fatalf("CheckProfileAccess status = %v", err)
		}
	})

	tests := []struct {
		name        string
		giveSession models.SessionID
		giveTarget  models.UserID
		wantErr     error
	}{
		{
			name:        "invalid session cannot view profile",
			giveSession: "missing",
			giveTarget:  _testAuthUser,
			wantErr:     models.ErrUnauthorized,
		},
		{
			name:        "another user's profile is forbidden",
			giveSession: _testAuthSession,
			giveTarget:  "other",
			wantErr:     models.ErrForbidden,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := client.CheckProfileAccess(t.Context(), tt.giveSession, tt.giveTarget)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("access error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

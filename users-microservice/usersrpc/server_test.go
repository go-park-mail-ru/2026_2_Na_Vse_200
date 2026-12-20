package usersrpc

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/users-microservice/profile"
	"2026_2_Na_Vse_200/pkg/logger"
	"2026_2_Na_Vse_200/pkg/rpcmetrics"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type sessionClientFunc func(context.Context, *authv1.SessionRequest) (*authv1.Session, error)

func (f sessionClientFunc) GetSession(ctx context.Context, req *authv1.SessionRequest, _ ...grpc.CallOption) (*authv1.Session, error) {
	return f(ctx, req)
}

func TestProfileOperationsRejectDeniedAccessBeforeStorage(t *testing.T) {
	const userID = "11111111-1111-4111-8111-111111111111"
	const requestID = "22222222-2222-4222-8222-222222222222"
	for _, tc := range []struct{ auth, want codes.Code }{
		{codes.Unauthenticated, codes.Unauthenticated},
		{codes.OK, codes.PermissionDenied},
		{codes.Unavailable, codes.Unavailable},
		{codes.DeadlineExceeded, codes.DeadlineExceeded},
	} {
		t.Run(tc.want.String(), func(t *testing.T) {
			checks := 0
			auth := sessionClientFunc(func(ctx context.Context, req *authv1.SessionRequest) (*authv1.Session, error) {
				checks++
				if req.GetSessionId() != "session" || logger.RequestID(ctx) != requestID {
					t.Errorf("session lookup lost session or request ID")
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Error("access check has no deadline")
				}
				if tc.auth != codes.OK {
					return nil, status.Error(tc.auth, "auth rejected request")
				}
				return &authv1.Session{UserId: "33333333-3333-4333-8333-333333333333"}, nil
			})
			server := NewServer(nil, auth)
			ctx := logger.WithRequestID(t.Context(), requestID)
			target := &usersv1.ProfileRequest{UserId: userID, SessionId: "session"}
			_, getErr := server.GetProfile(ctx, target)
			_, updateErr := server.UpdateProfile(ctx, &usersv1.UpdateProfileRequest{Target: target})
			_, uploadErr := server.UploadAvatar(ctx, &usersv1.UploadAvatarRequest{Target: target})
			for _, err := range []error{getErr, updateErr, uploadErr} {
				if status.Code(err) != tc.want {
					t.Errorf("error = %v, want %v", err, tc.want)
				}
			}
			if checks != 3 {
				t.Errorf("access checks = %d, want 3", checks)
			}
		})
	}
}

func TestUploadRejectsOversizeBeforeStorage(t *testing.T) {
	const userID = "11111111-1111-4111-8111-111111111111"
	server := NewServer(nil, sessionClientFunc(func(context.Context, *authv1.SessionRequest) (*authv1.Session, error) {
		return &authv1.Session{UserId: userID}, nil
	}))
	_, err := server.UploadAvatar(t.Context(), &usersv1.UploadAvatarRequest{
		Target: &usersv1.ProfileRequest{UserId: userID, SessionId: "session"},
		Image:  make([]byte, profile.MaxAvatarBytes+1),
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("error = %v, want InvalidArgument", err)
	}
}

func TestUsersInterceptorRecordsErrors(t *testing.T) {
	metrics := rpcmetrics.New("music-users")
	interceptor := metrics.Server(zerolog.Nop())
	_, err := interceptor(t.Context(), nil, &grpc.UnaryServerInfo{FullMethod: usersv1.UsersService_GetProfile_FullMethodName},
		func(context.Context, any) (any, error) {
			return nil, status.Error(codes.PermissionDenied, "denied")
		})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	metrics.Handler().ServeHTTP(response, httptest.NewRequest("GET", "/metrics", nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `grpc_requests_total{code="PermissionDenied",method="/users.v1.UsersService/GetProfile",service="music-users"} 1`) {
		t.Fatalf("expected the failed Users RPC in metrics, status=%d", response.Code)
	}
}

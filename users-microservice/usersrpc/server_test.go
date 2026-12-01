package usersrpc

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/internal/usecase/profile"
	"2026_2_Na_Vse_200/pkg/logger"
	"2026_2_Na_Vse_200/pkg/rpcmetrics"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type authorizerFunc func(context.Context, *authv1.CheckProfileAccessRequest) (*emptypb.Empty, error)

func (f authorizerFunc) CheckProfileAccess(ctx context.Context, req *authv1.CheckProfileAccessRequest, _ ...grpc.CallOption) (*emptypb.Empty, error) {
	return f(ctx, req)
}

func TestProfileOperationsRejectDeniedAccessBeforeStorage(t *testing.T) {
	const userID = "11111111-1111-4111-8111-111111111111"
	const requestID = "22222222-2222-4222-8222-222222222222"
	for _, tc := range []struct{ auth, want codes.Code }{
		{codes.Unauthenticated, codes.Unauthenticated},
		{codes.PermissionDenied, codes.PermissionDenied},
		{codes.Unavailable, codes.Unavailable},
		{codes.DeadlineExceeded, codes.DeadlineExceeded},
	} {
		t.Run(tc.auth.String(), func(t *testing.T) {
			checks := 0
			auth := authorizerFunc(func(ctx context.Context, req *authv1.CheckProfileAccessRequest) (*emptypb.Empty, error) {
				checks++
				if req.GetSessionId() != "session" || req.GetTargetUserId() != userID || logger.RequestID(ctx) != requestID {
					t.Errorf("access check lost target, session or request ID")
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Error("access check has no deadline")
				}
				return nil, status.Error(tc.auth, "auth rejected request")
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
	server := NewServer(nil, authorizerFunc(func(context.Context, *authv1.CheckProfileAccessRequest) (*emptypb.Empty, error) {
		return &emptypb.Empty{}, nil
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

package usersrpc

import (
	"context"
	"time"
	"uuid"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/pkg/models"
	"github.com/rs/zerolog"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type SessionClient interface {
	GetSession(context.Context, *authv1.SessionRequest, ...grpc.CallOption) (*authv1.Session, error)
}

func sessionOwner(client SessionClient) func(context.Context, string) (models.UserID, error) {
	return func(ctx context.Context, sessionID string) (models.UserID, error) {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		session, err := client.GetSession(ctx, &authv1.SessionRequest{SessionId: sessionID})
		if err != nil {
			switch status.Code(err) {
			case codes.Unauthenticated, codes.Canceled, codes.DeadlineExceeded:
				return "", err
			default:
				zerolog.Ctx(ctx).Error().Err(err).Msg("не удалось проверить сессию через Auth")
				return "", status.Error(codes.Unavailable, "authorization unavailable")
			}
		}
		accountID, err := uuid.Parse(session.GetUserId())
		if err != nil {
			zerolog.Ctx(ctx).Error().Msg("Auth вернул сессию без корректного ID пользователя")
			return "", status.Error(codes.Unavailable, "authorization unavailable")
		}
		return models.UserID(accountID.String()), nil
	}
}

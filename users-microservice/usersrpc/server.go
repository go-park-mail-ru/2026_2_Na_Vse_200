package usersrpc

import (
	"bytes"
	"context"
	"errors"
	"time"
	"uuid"

	authv1 "2026_2_Na_Vse_200/auth-microservice/api/auth/v1"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/profile"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"github.com/rs/zerolog"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ProfileAuthorizer interface {
	CheckProfileAccess(context.Context, *authv1.CheckProfileAccessRequest, ...grpc.CallOption) (*emptypb.Empty, error)
}

type Server struct {
	usersv1.UnimplementedUsersServiceServer
	profiles *profile.ProfileUsecase
	auth     ProfileAuthorizer
}

func NewServer(profiles *profile.ProfileUsecase, auth ProfileAuthorizer) *Server {
	return &Server{profiles: profiles, auth: auth}
}

func (s *Server) authorize(ctx context.Context, target *usersv1.ProfileRequest) (models.UserID, error) {
	if target.GetSessionId() == "" {
		return "", status.Error(codes.Unauthenticated, "session required")
	}
	id, err := uuid.Parse(target.GetUserId())
	if err != nil {
		return "", status.Error(codes.InvalidArgument, "invalid user ID")
	}

	// Auth checks both the session and ownership of this exact profile.
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, err = s.auth.CheckProfileAccess(ctx, &authv1.CheckProfileAccessRequest{
		SessionId: target.GetSessionId(), TargetUserId: id.String(),
	})
	if err != nil {
		switch status.Code(err) {
		case codes.Unauthenticated, codes.PermissionDenied, codes.Canceled, codes.DeadlineExceeded:
			return "", err
		default:
			zerolog.Ctx(ctx).Error().Err(err).Msg("не удалось проверить доступ через Auth")
			return "", status.Error(codes.Unavailable, "authorization unavailable")
		}
	}
	return models.UserID(id.String()), nil
}

func (s *Server) GetProfile(ctx context.Context, req *usersv1.ProfileRequest) (*usersv1.Profile, error) {
	id, err := s.authorize(ctx, req)
	if err != nil {
		return nil, err
	}
	user, err := s.profiles.Get(ctx, id, id)
	return encodeProfile(ctx, user, err)
}

func (s *Server) UpdateProfile(ctx context.Context, req *usersv1.UpdateProfileRequest) (*usersv1.Profile, error) {
	id, err := s.authorize(ctx, req.GetTarget())
	if err != nil {
		return nil, err
	}
	user, err := s.profiles.Update(ctx, id, id, profile.ProfileUpdateInput{
		Email: req.GetEmail(), DisplayName: req.GetDisplayName(),
	})
	return encodeProfile(ctx, user, err)
}

func (s *Server) UploadAvatar(ctx context.Context, req *usersv1.UploadAvatarRequest) (*usersv1.Profile, error) {
	id, err := s.authorize(ctx, req.GetTarget())
	if err != nil {
		return nil, err
	}
	image := req.GetImage()
	if len(image) == 0 || len(image) > profile.MaxAvatarBytes {
		return nil, profileStatus(ctx, models.ErrInvalidAvatar)
	}
	mime, err := profile.DetectAvatarMIME(image)
	if err != nil {
		return nil, profileStatus(ctx, err)
	}
	user, err := s.profiles.UploadAvatar(ctx, id, id, mime, int64(len(image)), bytes.NewReader(image))
	return encodeProfile(ctx, user, err)
}

func encodeProfile(ctx context.Context, user models.User, err error) (*usersv1.Profile, error) {
	if err != nil {
		return nil, profileStatus(ctx, err)
	}
	return &usersv1.Profile{
		Id: string(user.ID), Email: user.Email, DisplayName: user.DisplayName,
		AvatarUrl: user.AvatarURL, CreatedAt: timestamppb.New(user.CreatedAt),
	}, nil
}

func profileStatus(ctx context.Context, err error) error {
	var validation *models.ValidationError
	switch {
	case errors.As(err, &validation):
		return invalidFields(validation.Fields)
	case errors.Is(err, models.ErrInvalidAvatar):
		return invalidFields(map[string]string{"avatar": "Нужен JPEG, PNG или WebP до 2 МБ"})
	case errors.Is(err, models.ErrUnauthorized):
		return status.Error(codes.Unauthenticated, "invalid session")
	case errors.Is(err, models.ErrForbidden):
		return status.Error(codes.PermissionDenied, "profile access denied")
	case errors.Is(err, models.ErrEmailTaken):
		return status.Error(codes.AlreadyExists, "email already taken")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(err).Err()
	default:
		zerolog.Ctx(ctx).Error().Err(err).Msg("операция с профилем завершилась ошибкой")
		return status.Error(codes.Internal, "profile operation failed")
	}
}

func invalidFields(fields map[string]string) error {
	detail := &errdetails.BadRequest{}
	for name, message := range fields {
		detail.FieldViolations = append(detail.FieldViolations,
			&errdetails.BadRequest_FieldViolation{Field: name, Description: message})
	}
	failure := status.New(codes.InvalidArgument, "validation failed")
	if detailed, err := failure.WithDetails(detail); err == nil {
		return detailed.Err()
	}
	return failure.Err()
}

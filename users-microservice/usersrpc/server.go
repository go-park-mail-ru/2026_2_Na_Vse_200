package usersrpc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"uuid"

	"2026_2_Na_Vse_200/pkg/mediaurl"
	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/users-microservice/profile"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"github.com/rs/zerolog"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ProfileService interface {
	Get(context.Context, models.UserID, models.UserID) (models.User, error)
	Update(context.Context, models.UserID, models.UserID, profile.ProfileUpdateInput) (models.User, error)
	UploadAvatar(context.Context, models.UserID, models.UserID, string, int64, io.Reader) (models.User, error)
}

type Server struct {
	usersv1.UnimplementedUsersServiceServer
	profiles     ProfileService
	sessionOwner func(context.Context, string) (models.UserID, error)
}

func NewServer(profiles ProfileService, auth SessionClient) *Server {
	return &Server{profiles: profiles, sessionOwner: sessionOwner(auth)}
}

func (s *Server) authorize(ctx context.Context, target *usersv1.ProfileRequest) (owner, requested models.UserID, err error) {
	if target.GetSessionId() == "" {
		return "", "", status.Error(codes.Unauthenticated, "session required")
	}
	id, err := uuid.Parse(target.GetUserId())
	if err != nil {
		return "", "", status.Error(codes.InvalidArgument, "invalid user ID")
	}

	owner, err = s.sessionOwner(ctx, target.GetSessionId())
	if err != nil {
		return "", "", err
	}
	requested = models.UserID(id.String())
	// Reject a foreign target before processing an avatar or profile fields.
	if err := profile.EnsureOwner(owner, requested); err != nil {
		return "", "", profileStatus(ctx, err)
	}
	return owner, requested, nil
}

func (s *Server) GetProfile(ctx context.Context, req *usersv1.ProfileRequest) (*usersv1.Profile, error) {
	owner, id, err := s.authorize(ctx, req)
	if err != nil {
		return nil, err
	}
	user, err := s.profiles.Get(ctx, owner, id)
	return encodeProfile(ctx, user, err)
}

func (s *Server) UpdateProfile(ctx context.Context, req *usersv1.UpdateProfileRequest) (*usersv1.Profile, error) {
	owner, id, err := s.authorize(ctx, req.GetTarget())
	if err != nil {
		return nil, err
	}
	user, err := s.profiles.Update(ctx, owner, id, profile.ProfileUpdateInput{
		Email: req.GetEmail(), DisplayName: req.GetDisplayName(),
	})
	return encodeProfile(ctx, user, err)
}

func (s *Server) UploadAvatar(ctx context.Context, req *usersv1.UploadAvatarRequest) (*usersv1.Profile, error) {
	owner, id, err := s.authorize(ctx, req.GetTarget())
	if err != nil {
		return nil, err
	}
	image := req.GetImage()
	if len(image) == 0 || len(image) > profile.MaxAvatarBytes {
		return nil, profileStatus(ctx, models.ErrInvalidAvatar)
	}
	mime := http.DetectContentType(image)
	user, err := s.profiles.UploadAvatar(ctx, owner, id, mime, int64(len(image)), bytes.NewReader(image))
	return encodeProfile(ctx, user, err)
}

func encodeProfile(ctx context.Context, user models.User, err error) (*usersv1.Profile, error) {
	if err != nil {
		return nil, profileStatus(ctx, err)
	}
	return &usersv1.Profile{
		Id: string(user.ID), Email: user.Email, DisplayName: user.DisplayName,
		AvatarFileId: user.AvatarFileID.String(),
		AvatarUrl:    mediaurl.Path(user.AvatarFileID),
		CreatedAt:    timestamppb.New(user.CreatedAt),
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

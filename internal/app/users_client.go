package app

import (
	"context"

	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/profile"
	usersv1 "2026_2_Na_Vse_200/users-microservice/api/users/v1"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type usersClient struct {
	rpc usersv1.UsersServiceClient
}

func newUsersClient(conn grpc.ClientConnInterface) *usersClient {
	return &usersClient{rpc: usersv1.NewUsersServiceClient(conn)}
}

func profileTarget(sessionID models.SessionID, id models.UserID) *usersv1.ProfileRequest {
	return &usersv1.ProfileRequest{SessionId: string(sessionID), UserId: string(id)}
}

func (c *usersClient) Get(ctx context.Context, sessionID models.SessionID, id models.UserID) (models.User, error) {
	result, err := c.rpc.GetProfile(ctx, profileTarget(sessionID, id))
	return decodeProfile(result, err)
}

func (c *usersClient) Update(ctx context.Context, sessionID models.SessionID, id models.UserID, in profile.ProfileUpdateInput) (models.User, error) {
	result, err := c.rpc.UpdateProfile(ctx, &usersv1.UpdateProfileRequest{
		Target: profileTarget(sessionID, id), Email: in.Email, DisplayName: in.DisplayName,
	})
	return decodeProfile(result, err)
}

func (c *usersClient) UploadAvatar(ctx context.Context, sessionID models.SessionID, id models.UserID, image []byte) (models.User, error) {
	result, err := c.rpc.UploadAvatar(ctx, &usersv1.UploadAvatarRequest{Target: profileTarget(sessionID, id), Image: image})
	return decodeProfile(result, err)
}

func decodeProfile(result *usersv1.Profile, err error) (models.User, error) {
	if err != nil {
		switch status.Code(err) {
		case codes.Unauthenticated:
			return models.User{}, models.ErrUnauthorized
		case codes.PermissionDenied:
			return models.User{}, models.ErrForbidden
		case codes.AlreadyExists:
			return models.User{}, models.ErrEmailTaken
		case codes.InvalidArgument:
			for _, detail := range status.Convert(err).Details() {
				if validation, ok := detail.(*errdetails.BadRequest); ok {
					fields := make(map[string]string)
					for _, violation := range validation.GetFieldViolations() {
						fields[violation.GetField()] = violation.GetDescription()
					}
					return models.User{}, &models.ValidationError{Fields: fields}
				}
			}
		}
		return models.User{}, mapRPCDependencyError(err)
	}
	if err := result.GetCreatedAt().CheckValid(); err != nil {
		return models.User{}, err
	}
	return models.User{
		ID: models.UserID(result.GetId()), Email: result.GetEmail(), DisplayName: result.GetDisplayName(),
		AvatarFileID: rpcMediaFileID(result.GetAvatarFileId(), result.GetAvatarUrl()), CreatedAt: result.GetCreatedAt().AsTime(),
	}, nil
}

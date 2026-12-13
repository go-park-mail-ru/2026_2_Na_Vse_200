package auth

import (
	"2026_2_Na_Vse_200/internal/delivery/mediaurl"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/security"
)

//easyjson:json
type userResponse struct {
	ID          string  `json:"id"`
	Email       string  `json:"email"`
	DisplayName string  `json:"display_name"`
	AvatarURL   *string `json:"avatar_url"`
}

func newUserResponse(user models.User) userResponse {
	return userResponse{
		ID:          string(user.ID),
		Email:       user.Email,
		DisplayName: security.EscapeText(user.DisplayName),
		AvatarURL:   mediaurl.OptionalPath(user.AvatarFileID),
	}
}

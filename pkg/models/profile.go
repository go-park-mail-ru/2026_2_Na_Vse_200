package models

type ProfileUpdateInput struct {
	Email       string
	DisplayName string
}

const MaxAvatarBytes = 2_097_152

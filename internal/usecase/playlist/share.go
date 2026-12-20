package playlist

import (
	"2026_2_Na_Vse_200/pkg/models"
	"context"
	"crypto/rand"
	"encoding/base64"
)

func (u *Usecase) Share(ctx context.Context, owner models.UserID, id string) (string, error) {
	var key [32]byte
	rand.Read(key[:])
	return u.repo.SetShare(ctx, owner, id, base64.RawURLEncoding.EncodeToString(key[:]))
}

func (u *Usecase) Revoke(ctx context.Context, owner models.UserID, id string) error {
	_, err := u.repo.SetShare(ctx, owner, id, "")
	return err
}

func validToken(token string) bool {
	if len(token) != 43 {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(token)
	return err == nil && len(b) == 32
}

func (u *Usecase) Shared(ctx context.Context, token string) (models.PlaylistPage, error) {
	if !validToken(token) {
		return models.PlaylistPage{}, models.ErrPlaylistNotFound
	}
	return u.repo.Shared(ctx, token)
}

func (u *Usecase) SharedCover(ctx context.Context, token string) (models.MediaFile, error) {
	if !validToken(token) {
		return models.MediaFile{}, models.ErrPlaylistNotFound
	}
	return u.repo.SharedCover(ctx, token)
}

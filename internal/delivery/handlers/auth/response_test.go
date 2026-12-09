package auth

import (
	"2026_2_Na_Vse_200/internal/models"
	"testing"
)

func TestUserResponseEscapesDisplayName(t *testing.T) {
	got := newUserResponse(models.User{DisplayName: `<script>alert(1)</script>`})
	if got.DisplayName != `&lt;script&gt;alert(1)&lt;/script&gt;` {
		t.Fatalf("display_name = %q, ожидалось экранирование", got.DisplayName)
	}
}

func TestUserResponseAvatar(t *testing.T) {
	id := models.MediaFileID("11111111-1111-4111-8111-111111111111")
	const url = "/api/v1/media/11111111-1111-4111-8111-111111111111"

	withAvatar := newUserResponse(models.User{AvatarFileID: &id})
	if withAvatar.AvatarURL == nil {
		t.Fatal("аватар потерялся")
	}

	if *withAvatar.AvatarURL != url {
		t.Errorf("аватар = %q, ожидался %q", *withAvatar.AvatarURL, url)
	}

	if withoutAvatar := newUserResponse(models.User{}); withoutAvatar.AvatarURL != nil {
		t.Errorf("аватар = %q, ожидался nil", *withoutAvatar.AvatarURL)
	}
}

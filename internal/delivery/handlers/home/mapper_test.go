package home

import (
	"testing"
	"time"

	"2026_2_Na_Vse_200/internal/models"
)

func TestTrackResponsesCoverURL(t *testing.T) {
	id := models.MediaFileID("11111111-1111-4111-8111-111111111111")
	got := NewTrackResponses([]models.Track{{CoverFileID: &id}, {}})
	if got[1].CoverURL != nil {
		t.Errorf("у трека без обложки ссылка %q, ожидался nil", *got[1].CoverURL)
	}

	const want = "/api/v1/media/11111111-1111-4111-8111-111111111111"
	if got[0].CoverURL == nil || *got[0].CoverURL != want {
		t.Fatalf("ожидалась ссылка на обложку %q, получено %+v", want, got[0])
	}
}

func TestFormatReleaseDate(t *testing.T) {
	if got := formatReleaseDate(nil); got != nil {
		t.Errorf("для неизвестной даты вернулось %q, ожидался nil", *got)
	}

	moscow := time.FixedZone("MSK", 3*60*60)
	date := time.Date(2024, 8, 1, 1, 30, 0, 0, moscow)

	got := formatReleaseDate(&date)
	if got == nil {
		t.Fatal("для известной даты вернулся nil")
	}

	if *got != "2024-07-31" {
		t.Errorf("дата = %q, ожидалась %q", *got, "2024-07-31")
	}
}

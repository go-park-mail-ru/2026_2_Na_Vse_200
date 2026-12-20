package playlist

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"2026_2_Na_Vse_200/pkg/models"
)

func TestAddTracksRejectsEmptyElements(t *testing.T) {
	for _, ids := range []string{`[null]`, `[""]`, `["track",null]`} {
		t.Run(ids, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"track_ids":`+ids+`}`))
			w := httptest.NewRecorder()
			New(nil, nil).addTracks(w, req, "owner")
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), models.CodeValidationFailed) {
				t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestImportRejectsEmptyTrackElements(t *testing.T) {
	for _, ids := range []string{`[null]`, `[""]`, `["track",null]`} {
		t.Run(ids, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for key, value := range map[string]string{"name": "Плейлист", "legacy_id": "legacy", "track_ids": ids} {
				if err := writer.WriteField(key, value); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			w := httptest.NewRecorder()
			New(nil, nil).importPlaylist(w, req, "owner")
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), models.CodeValidationFailed) {
				t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
			}
		})
	}
}

type coverUsecase struct {
	Usecase
	fileID string
}

func (u *coverUsecase) Cover(_ context.Context, _ models.UserID, _, fileID string) (models.MediaFile, error) {
	u.fileID = fileID
	return models.MediaFile{}, models.ErrPlaylistNotFound
}

func TestCoverCanonicalizesFileID(t *testing.T) {
	const fileID = "abcdef01-2345-4678-9abc-def012345678"
	for _, test := range []struct{ raw, want string }{
		{raw: strings.ToUpper(fileID), want: fileID},
		{raw: "invalid", want: ""},
	} {
		t.Run(test.raw, func(t *testing.T) {
			u := &coverUsecase{}
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.SetPathValue("fileId", test.raw)
			w := httptest.NewRecorder()
			New(u, nil).cover(w, req, "owner")
			if w.Code != http.StatusNotFound || u.fileID != test.want {
				t.Fatalf("status = %d, fileID = %q, want %q", w.Code, u.fileID, test.want)
			}
		})
	}
}

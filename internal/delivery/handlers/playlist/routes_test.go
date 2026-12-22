package playlist

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"2026_2_Na_Vse_200/internal/delivery/middleware"
	playlistusecase "2026_2_Na_Vse_200/internal/usecase/playlist"
	"2026_2_Na_Vse_200/pkg/models"
)

const routeTrack = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"

type routeRepository struct {
	playlistusecase.Repository
	t       *testing.T
	page    models.PlaylistPage
	file    models.MediaFile
	token   string
	write   playlistusecase.WriteInput
	change  models.PlaylistTrackChange
	deleted bool
}

func (r *routeRepository) checkOwner(owner models.UserID) {
	r.t.Helper()
	if owner != "listener" {
		r.t.Errorf("owner = %q, want listener", owner)
	}
}

func (r *routeRepository) List(_ context.Context, owner models.UserID) ([]models.PlaylistPage, error) {
	r.checkOwner(owner)
	return []models.PlaylistPage{r.page}, nil
}

func (r *routeRepository) Get(_ context.Context, owner models.UserID, id string) (models.PlaylistPage, error) {
	r.checkOwner(owner)
	if id != string(r.page.ID) {
		return models.PlaylistPage{}, models.ErrPlaylistNotFound
	}
	return r.page, nil
}

func (r *routeRepository) Write(_ context.Context, owner models.UserID, input playlistusecase.WriteInput) (playlistusecase.WriteResult, error) {
	r.checkOwner(owner)
	r.write = input
	page := r.page
	page.Title, page.Description = input.Name, input.Description
	return playlistusecase.WriteResult{Import: models.PlaylistImportResult{
		Playlist: page, Created: true, SkippedTrackIDs: []string{"unknown"},
	}}, nil
}

func (r *routeRepository) ChangeTracks(ctx context.Context, owner models.UserID, id string, change models.PlaylistTrackChange) (models.PlaylistPage, error) {
	r.change = change
	return r.Get(ctx, owner, id)
}

func (r *routeRepository) Delete(ctx context.Context, owner models.UserID, id string) (string, error) {
	_, err := r.Get(ctx, owner, id)
	r.deleted = err == nil
	return "", err
}

func (r *routeRepository) SetShare(ctx context.Context, owner models.UserID, id, token string) (string, error) {
	if _, err := r.Get(ctx, owner, id); err != nil {
		return "", err
	}
	r.token = token
	return token, nil
}

func (r *routeRepository) Shared(_ context.Context, token string) (models.PlaylistPage, error) {
	if r.token == "" || token != r.token {
		return models.PlaylistPage{}, models.ErrPlaylistNotFound
	}
	return r.page, nil
}

func (r *routeRepository) SharedCover(ctx context.Context, token string) (models.MediaFile, error) {
	if _, err := r.Shared(ctx, token); err != nil {
		return models.MediaFile{}, err
	}
	if r.file.StorageKey == "" {
		return models.MediaFile{}, models.ErrMediaFileNotFound
	}
	return r.file, nil
}

func (r *routeRepository) Cover(ctx context.Context, owner models.UserID, id, fileID string) (models.MediaFile, error) {
	if _, err := r.Get(ctx, owner, id); err != nil || fileID != string(*r.page.CoverFileID) {
		return models.MediaFile{}, models.ErrPlaylistNotFound
	}
	return r.file, nil
}

type routeBlobs struct{}

func (routeBlobs) Open(path string) (*os.File, error) { return os.Open(path) }

func TestPlaylistRoutes(t *testing.T) {
	coverID := models.MediaFileID(routeTrack)
	path := filepath.Join(t.TempDir(), "cover.png")
	cover := []byte("cover bytes")
	if err := os.WriteFile(path, cover, 0600); err != nil {
		t.Fatal(err)
	}
	repo := &routeRepository{
		t: t,
		page: models.PlaylistPage{ID: "mix", Title: "Road mix", Description: "Travel", CoverFileID: &coverID, TrackCount: 1, IsShared: true,
			Tracks: []models.Track{{ID: routeTrack, Title: "First track"}}},
		file: models.MediaFile{StorageKey: path, MIMEType: "image/png"},
	}
	mux := http.NewServeMux()
	auth := middleware.WithAuth("session", func(context.Context, models.SessionID) (models.Session, error) {
		return models.Session{UserID: "listener"}, nil
	})
	New(playlistusecase.New(repo, nil), routeBlobs{}).Register(mux, auth)
	const own = "/api/v1/playlists"
	call := func(method, path, body, contentType string, session bool, status int, fields ...string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		if session {
			req.AddCookie(&http.Cookie{Name: "session", Value: "valid"})
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, status, rec.Body)
		}
		for _, field := range fields {
			if !strings.Contains(rec.Body.String(), field) {
				t.Fatalf("%s %s missing %s: %s", method, path, field, rec.Body)
			}
		}
		return rec
	}
	call("GET", own, "", "", false, 401, models.CodeUnauthorized)
	call("GET", own, "", "", true, 200, `"name":"Road mix"`, `"track_count":1`)
	call("GET", own+"/missing", "", "", true, 404, models.CodeNotFound)
	call("GET", own+"/mix", "", "", true, 200, `"is_shared":true`, `"title":"First track"`)
	call("POST", own, `{"name":" New mix ","description":" Notes "}`, "application/json", true, 201, `"name":"New mix"`)
	if repo.write.ID != "" || repo.write.Name != "New mix" || repo.write.Description != "Notes" {
		t.Fatalf("create input = %+v", repo.write)
	}
	call("PUT", own+"/mix", `{"name":"Updated"}`, "application/json", true, 200, `"name":"Updated"`)
	if repo.write.ID != "mix" {
		t.Fatalf("update input = %+v", repo.write)
	}
	call("POST", own, `{"name":`, "application/json", true, 400, models.CodeValidationFailed)
	call("POST", own, `{"name":" "}`, "application/json", true, 400, models.CodeValidationFailed)
	call("POST", own+"/mix/tracks", `{}`, "application/json", true, 400, models.CodeValidationFailed)
	call("POST", own+"/mix/tracks", `{"track_ids":["`+routeTrack+`"]}`, "application/json", true, 200)
	if !reflect.DeepEqual(repo.change, models.PlaylistTrackChange{Add: []string{routeTrack}}) {
		t.Fatalf("add input = %+v", repo.change)
	}
	call("DELETE", own+"/mix/tracks/invalid", "", "", true, 404)
	call("DELETE", own+"/mix/tracks/"+strings.ToUpper(routeTrack), "", "", true, 200)
	if repo.change.Remove != routeTrack {
		t.Fatalf("remove input = %+v", repo.change)
	}
	call("GET", own+"/mix/cover/"+routeTrack, "", "", true, 200, string(cover))
	call("POST", own+"/missing/share", "", "", true, 404)
	share := call("POST", own+"/mix/share", "", "", true, 200)
	if repo.token == "" || !strings.Contains(share.Body.String(), `"share_token":"`+repo.token+`"`) {
		t.Fatalf("share response does not return the saved token: %s", share.Body)
	}
	shared := "/api/v1/shared/playlists/" + repo.token
	rec := call("GET", shared, "", "", false, 200, shared+"/cover")
	if strings.Contains(rec.Body.String(), "is_shared") || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("public shared detail: headers = %v, body = %s", rec.Header(), rec.Body)
	}
	rec = call("GET", shared+"/cover", "", "", false, 200, string(cover))
	if rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("cover headers = %v", rec.Header())
	}
	repo.file = models.MediaFile{}
	call("GET", shared+"/cover", "", "", false, 404, models.CodeNotFound)
	call("DELETE", own+"/missing/share", "", "", true, 404)
	call("DELETE", own+"/mix/share", "", "", true, 204)
	call("GET", shared, "", "", false, 404)
	call("GET", "/api/v1/shared/playlists/invalid", "", "", false, 404)
	call("DELETE", own+"/missing", "", "", true, 404)
	call("DELETE", own+"/mix", "", "", true, 204)
	if !repo.deleted {
		t.Fatal("playlist was not deleted")
	}
}

func TestPlaylistMultipartImport(t *testing.T) {
	var cover bytes.Buffer
	if err := png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	repo := &routeRepository{t: t, page: models.PlaylistPage{ID: "mix"}}
	h := New(playlistusecase.New(repo, nil), nil)
	for _, tt := range []struct {
		name, account string
		cover         []byte
		status        int
		want          string
	}{
		{name: "new import", account: "listener", status: 201, want: `"skipped_track_ids":["unknown"]`},
		{name: "foreign source account", account: "someone-else", status: 403, want: models.CodeForbidden},
		{name: "invalid image", cover: []byte("text"), status: 400, want: models.CodeValidationFailed},
		{name: "oversized image", cover: make([]byte, _coverLimit+1), status: 413, want: models.CodeValidationFailed},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			for key, value := range map[string]string{
				"name": "Imported", "legacy_id": "legacy", "source_account_id": tt.account, "track_ids": `["unknown"]`,
			} {
				if err := writer.WriteField(key, value); err != nil {
					t.Fatal(err)
				}
			}
			if tt.cover != nil {
				part, err := writer.CreateFormFile("cover", "cover.png")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write(tt.cover); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest("POST", "/", &body)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			rec := httptest.NewRecorder()
			h.importPlaylist(rec, req, "listener")
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.want) {
				t.Fatalf("import status = %d: %s", rec.Code, rec.Body)
			}
			if tt.status == 201 && (repo.write.LegacyID != "legacy" || !reflect.DeepEqual(repo.write.TrackIDs, []string{"unknown"})) {
				t.Fatalf("import input = %+v", repo.write)
			}
		})
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("cover", "cover.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cover.WriteTo(part); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	form, err := parseForm(httptest.NewRecorder(), req)
	if err != nil || form.Playlist.CoverMIME != "image/png" || len(form.Playlist.Cover) == 0 {
		t.Fatalf("parsed cover = %s, %d bytes, %v", form.Playlist.CoverMIME, len(form.Playlist.Cover), err)
	}
}

func TestPlaylistRequestErrors(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		code   string
	}{
		{models.ErrPlaylistImportDeleted, 410, "playlist_import_deleted"},
		{errors.New("database unreachable"), 500, models.CodeInternal},
	} {
		rec := httptest.NewRecorder()
		writeError(t.Context(), rec, tt.err)
		if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.code) {
			t.Fatalf("error %v mapped to %d: %s", tt.err, rec.Code, rec.Body)
		}
	}
}

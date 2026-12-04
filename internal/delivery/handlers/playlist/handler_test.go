package playlist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/models"
)

const (
	_playlistsURL = "/api/v1/playlists"
	_playlistURL  = _playlistsURL + "/playlist-1"
	_coverURL     = _playlistURL + "/cover/cover-1"
	_trackID      = "11111111-1111-4111-8111-111111111111"
	_ownerID      = models.UserID("owner-1")
)

type repositoryCall struct {
	action, id, fileID string
	owner              models.UserID
	input              models.PlaylistInput
	change             models.PlaylistTrackChange
	trackIDs           []string
}

type repositoryStub struct {
	calls   []repositoryCall
	page    models.PlaylistPage
	created bool
	err     error
}

func (s *repositoryStub) List(
	_ context.Context,
	owner models.UserID,
) ([]models.PlaylistPage, error) {
	s.calls = append(s.calls, repositoryCall{action: "list", owner: owner})
	return []models.PlaylistPage{s.page}, s.err
}

func (s *repositoryStub) Get(
	_ context.Context,
	owner models.UserID,
	id string,
) (models.PlaylistPage, error) {
	s.calls = append(s.calls, repositoryCall{action: "get", owner: owner, id: id})
	return s.page, s.err
}

func (s *repositoryStub) Save(
	_ context.Context,
	owner models.UserID,
	id string,
	input models.PlaylistInput,
) (models.PlaylistPage, error) {
	s.calls = append(s.calls, repositoryCall{action: "save", owner: owner, id: id, input: input})
	return s.page, s.err
}

func (s *repositoryStub) Import(
	_ context.Context,
	owner models.UserID,
	id string,
	input models.PlaylistInput,
	trackIDs []string,
) (models.PlaylistImportResult, error) {
	s.calls = append(s.calls, repositoryCall{
		action:   "import",
		owner:    owner,
		id:       id,
		input:    input,
		trackIDs: trackIDs,
	})
	return models.PlaylistImportResult{
		Playlist:        s.page,
		SkippedTrackIDs: []string{"missing"},
		Created:         s.created,
	}, s.err
}

func (s *repositoryStub) ChangeTracks(
	_ context.Context,
	owner models.UserID,
	id string,
	change models.PlaylistTrackChange,
) (models.PlaylistPage, error) {
	s.calls = append(s.calls, repositoryCall{action: "tracks", owner: owner, id: id, change: change})
	return s.page, s.err
}

func (s *repositoryStub) Delete(_ context.Context, owner models.UserID, id string) error {
	s.calls = append(s.calls, repositoryCall{action: "delete", owner: owner, id: id})
	return s.err
}

func (s *repositoryStub) Cover(
	_ context.Context,
	owner models.UserID,
	id string,
	fileID string,
) (models.MediaFile, error) {
	s.calls = append(s.calls, repositoryCall{action: "cover", owner: owner, id: id, fileID: fileID})
	return models.MediaFile{StorageKey: "covers/cover-1", MIMEType: "image/png"}, s.err
}

type openCover func(string) (*os.File, error)

func (open openCover) Open(key string) (*os.File, error) { return open(key) }

type playlistResponse struct {
	ID          models.PlaylistID `json:"id"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	CoverURL    *string           `json:"cover_url"`
	TrackCount  int               `json:"track_count"`
	Tracks      []struct {
		Title string `json:"title"`
	} `json:"tracks"`
}

func playlistRoutes(repo Repository, blobs Blobs) *http.ServeMux {
	mux := http.NewServeMux()
	session := func(_ context.Context, id models.SessionID) (models.Session, error) {
		if id != "known-session" {
			return models.Session{}, models.ErrSessionNotFound
		}
		return models.Session{ID: id, UserID: _ownerID}, nil
	}
	New(repo, blobs).Register(mux, middleware.WithAuth("session_id", session))
	return mux
}

func signedPlaylistRequest(method, path string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, path, body)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "known-session"})
	return req
}

func servePlaylist(mux http.Handler, req *http.Request) *httptest.ResponseRecorder {
	result := httptest.NewRecorder()
	mux.ServeHTTP(result, req)
	return result
}

func checkPlaylistStatus(t *testing.T, result *httptest.ResponseRecorder, want int) {
	t.Helper()
	if result.Code != want {
		t.Fatalf("HTTP status = %d, want %d: %s", result.Code, want, result.Body)
	}
}

func checkPlaylistCall(t *testing.T, repo *repositoryStub, want repositoryCall) {
	t.Helper()
	want.owner = _ownerID
	if !reflect.DeepEqual(repo.calls, []repositoryCall{want}) {
		t.Fatalf("calls = %+v, want %+v", repo.calls, want)
	}
}

func checkPlaylistCacheControl(t *testing.T, result *httptest.ResponseRecorder) {
	t.Helper()
	if got := result.Header().Get("Cache-Control"); got != "private, no-store" {
		t.Fatalf("Cache-Control = %q, want private, no-store", got)
	}
}

func multipartPlaylist(t *testing.T, fields map[string]string, cover []byte) (string, io.Reader) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for name, value := range fields {
		if err := form.WriteField(name, value); err != nil {
			t.Fatal(err)
		}
	}
	if cover != nil {
		part, err := form.CreateFormFile("cover", "cover.png")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(cover); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return form.FormDataContentType(), &body
}

func testPlaylistPage() models.PlaylistPage {
	coverID := models.MediaFileID("cover-1")
	return models.PlaylistPage{
		ID:          "playlist-1",
		Title:       "Evening",
		Description: "My selection",
		CoverFileID: &coverID,
		TrackCount:  1,
		Tracks:      []models.Track{{ID: _trackID, Title: "Track"}},
	}
}

func TestPlaylistList(t *testing.T) {
	page := testPlaylistPage()
	repo := &repositoryStub{page: page}
	req := signedPlaylistRequest(http.MethodGet, _playlistsURL, nil)
	result := servePlaylist(playlistRoutes(repo, nil), req)
	checkPlaylistStatus(t, result, http.StatusOK)
	checkPlaylistCacheControl(t, result)
	checkPlaylistCall(t, repo, repositoryCall{action: "list"})

	var body struct {
		Playlists []playlistResponse `json:"playlists"`
	}
	if err := json.Unmarshal(result.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Playlists) != 1 {
		t.Fatalf("playlists = %v, want one playlist", body.Playlists)
	}
	item := body.Playlists[0]
	if item.ID != page.ID || item.Name != page.Title || item.TrackCount != 1 {
		t.Fatalf("unexpected playlist card: %+v", item)
	}
	if item.CoverURL == nil || *item.CoverURL != _coverURL {
		t.Fatalf("playlist card missing cover at %q: %s", _coverURL, result.Body)
	}
}

func TestPlaylistDetail(t *testing.T) {
	page := testPlaylistPage()
	repo := &repositoryStub{page: page}
	req := signedPlaylistRequest(http.MethodGet, _playlistURL, nil)
	result := servePlaylist(playlistRoutes(repo, nil), req)
	checkPlaylistStatus(t, result, http.StatusOK)
	checkPlaylistCacheControl(t, result)
	checkPlaylistCall(t, repo, repositoryCall{action: "get", id: "playlist-1"})
	checkPlaylistDetail(t, result, page)
}

func checkPlaylistDetail(
	t *testing.T,
	result *httptest.ResponseRecorder,
	want models.PlaylistPage,
) {
	t.Helper()
	var body playlistResponse
	if err := json.Unmarshal(result.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.ID != want.ID || body.Name != want.Title || body.Description != want.Description ||
		len(body.Tracks) != 1 || body.Tracks[0].Title != want.Tracks[0].Title {
		t.Fatalf("unexpected playlist details: %s", result.Body)
	}
}

func TestSavePlaylist(t *testing.T) {
	tests := []struct {
		name       string
		giveMethod string
		givePath   string
		giveBody   string
		wantStatus int
		wantCall   repositoryCall
	}{
		{
			name:       "create",
			giveMethod: http.MethodPost,
			givePath:   _playlistsURL,
			giveBody:   `{"name":" Evening ","description":" My selection "}`,
			wantStatus: http.StatusCreated,
			wantCall: repositoryCall{
				action: "save",
				input:  models.PlaylistInput{Name: "Evening", Description: "My selection"},
			},
		},
		{
			name:       "update",
			giveMethod: http.MethodPut,
			givePath:   _playlistURL,
			giveBody:   `{"name":"Evening"}`,
			wantStatus: http.StatusOK,
			wantCall: repositoryCall{
				action: "save",
				id:     "playlist-1",
				input:  models.PlaylistInput{Name: "Evening"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := testPlaylistPage()
			repo := &repositoryStub{page: page}
			req := signedPlaylistRequest(tt.giveMethod, tt.givePath, strings.NewReader(tt.giveBody))
			req.Header.Set("Content-Type", "application/json")
			result := servePlaylist(playlistRoutes(repo, nil), req)

			checkPlaylistStatus(t, result, tt.wantStatus)
			checkPlaylistCacheControl(t, result)
			checkPlaylistCall(t, repo, tt.wantCall)
			checkPlaylistDetail(t, result, page)
		})
	}
}

func TestPlaylistChangeTracks(t *testing.T) {
	tests := []struct {
		name       string
		giveMethod string
		givePath   string
		giveBody   string
		wantChange models.PlaylistTrackChange
	}{
		{
			name:       "add",
			giveMethod: http.MethodPost,
			givePath:   _playlistURL + "/tracks",
			giveBody:   `{"track_ids":["` + _trackID + `"]}`,
			wantChange: models.PlaylistTrackChange{Add: []string{_trackID}},
		},
		{
			name:       "remove",
			giveMethod: http.MethodDelete,
			givePath:   _playlistURL + "/tracks/" + _trackID,
			wantChange: models.PlaylistTrackChange{Remove: _trackID},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			page := testPlaylistPage()
			repo := &repositoryStub{page: page}
			req := signedPlaylistRequest(tt.giveMethod, tt.givePath, strings.NewReader(tt.giveBody))
			req.Header.Set("Content-Type", "application/json")
			result := servePlaylist(playlistRoutes(repo, nil), req)

			checkPlaylistStatus(t, result, http.StatusOK)
			checkPlaylistCacheControl(t, result)
			checkPlaylistCall(t, repo, repositoryCall{
				action: "tracks",
				id:     "playlist-1",
				change: tt.wantChange,
			})
			checkPlaylistDetail(t, result, page)
		})
	}
}

func TestDeletePlaylist(t *testing.T) {
	repo := &repositoryStub{}
	req := signedPlaylistRequest(http.MethodDelete, _playlistURL, nil)
	result := servePlaylist(playlistRoutes(repo, nil), req)
	checkPlaylistStatus(t, result, http.StatusNoContent)
	checkPlaylistCacheControl(t, result)
	checkPlaylistCall(t, repo, repositoryCall{action: "delete", id: "playlist-1"})
	if result.Body.Len() != 0 {
		t.Fatalf("delete returned a body: %s", result.Body)
	}
}

func TestPlaylistImport(t *testing.T) {
	var cover bytes.Buffer
	if err := png.Encode(&cover, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		giveAccount string
		giveCreated bool
		wantStatus  int
	}{
		{
			name:        "new",
			giveAccount: string(_ownerID),
			giveCreated: true,
			wantStatus:  http.StatusCreated,
		},
		{name: "retry", wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repositoryStub{
				page:    models.PlaylistPage{ID: "playlist-1"},
				created: tt.giveCreated,
			}
			fields := map[string]string{
				"name":              " Imported ",
				"legacy_id":         "legacy-1",
				"source_account_id": tt.giveAccount,
				"track_ids":         `["missing"]`,
			}
			result := importPlaylistRequest(t, repo, fields, cover.Bytes())
			checkPlaylistStatus(t, result, tt.wantStatus)
			checkPlaylistCall(t, repo, repositoryCall{
				action:   "import",
				id:       "legacy-1",
				trackIDs: []string{"missing"},
				input: models.PlaylistInput{
					Name:      "Imported",
					CoverMIME: "image/png",
					Cover:     cover.Bytes(),
				},
			})
			var body struct {
				Playlist playlistResponse `json:"playlist"`
				Skipped  []string         `json:"skipped_track_ids"`
			}
			if err := json.Unmarshal(result.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Playlist.ID != "playlist-1" || !reflect.DeepEqual(body.Skipped, []string{"missing"}) {
				t.Fatalf("unexpected import response: %s", result.Body)
			}
		})
	}
}

func TestImportPlaylistValidation(t *testing.T) {
	tests := []struct {
		name        string
		giveAccount string
		giveLegacy  string
		giveTracks  string
		wantStatus  int
	}{
		{
			name:        "wrong account",
			giveAccount: "other",
			giveLegacy:  "legacy-1",
			giveTracks:  `[]`,
			wantStatus:  http.StatusForbidden,
		},
		{
			name:       "bad legacy ID",
			giveLegacy: "../legacy",
			giveTracks: `[]`,
			wantStatus: http.StatusBadRequest,
		},
		{name: "missing tracks", giveLegacy: "legacy-1", wantStatus: http.StatusBadRequest},
		{
			name:       "invalid track list",
			giveLegacy: "legacy-1",
			giveTracks: `{}`,
			wantStatus: http.StatusBadRequest,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repositoryStub{}
			result := importPlaylistRequest(t, repo, map[string]string{
				"name":              "Imported",
				"source_account_id": tt.giveAccount,
				"legacy_id":         tt.giveLegacy,
				"track_ids":         tt.giveTracks,
			}, nil)
			checkPlaylistStatus(t, result, tt.wantStatus)
			if len(repo.calls) != 0 {
				t.Fatalf("invalid import reached the repository: %+v", repo.calls)
			}
		})
	}
}

func TestImportPreviouslyDeletedPlaylist(t *testing.T) {
	repo := &repositoryStub{err: models.ErrPlaylistImportDeleted}
	result := importPlaylistRequest(t, repo, map[string]string{
		"name":      "Imported",
		"legacy_id": "legacy-1",
		"track_ids": `["missing"]`,
	}, nil)
	checkPlaylistStatus(t, result, http.StatusGone)
	checkPlaylistCall(t, repo, repositoryCall{
		action:   "import",
		id:       "legacy-1",
		trackIDs: []string{"missing"},
		input:    models.PlaylistInput{Name: "Imported"},
	})
}

func importPlaylistRequest(
	t *testing.T,
	repo Repository,
	fields map[string]string,
	cover []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	contentType, input := multipartPlaylist(t, fields, cover)
	req := signedPlaylistRequest(http.MethodPost, _playlistsURL+"/import", input)
	req.Header.Set("Content-Type", contentType)
	return servePlaylist(playlistRoutes(repo, nil), req)
}

func TestPlaylistRequiresSession(t *testing.T) {
	repo := &repositoryStub{}
	req := httptest.NewRequest(http.MethodGet, _playlistsURL, nil)
	result := servePlaylist(playlistRoutes(repo, nil), req)
	checkPlaylistStatus(t, result, http.StatusUnauthorized)
	if len(repo.calls) != 0 {
		t.Fatalf("unauthorized request reached the repository: %+v", repo.calls)
	}
}

func TestPlaylistRejectsInvalidRequests(t *testing.T) {
	tests := []struct {
		name       string
		giveMethod string
		givePath   string
		giveBody   string
		wantStatus int
	}{
		{
			name:       "blank name",
			giveMethod: http.MethodPost,
			givePath:   _playlistsURL,
			giveBody:   `{"name":" "}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "name too long",
			giveMethod: http.MethodPost,
			givePath:   _playlistsURL,
			giveBody:   `{"name":"` + strings.Repeat("я", 101) + `"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "description too long",
			giveMethod: http.MethodPost,
			givePath:   _playlistsURL,
			giveBody:   `{"name":"ok","description":"` + strings.Repeat("я", 501) + `"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid character",
			giveMethod: http.MethodPost,
			givePath:   _playlistsURL,
			giveBody:   `{"name":"a\u0000b"}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "unknown field",
			giveMethod: http.MethodPost,
			givePath:   _playlistsURL,
			giveBody:   `{"name":"ok","other":true}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "second JSON value",
			giveMethod: http.MethodPost,
			givePath:   _playlistsURL,
			giveBody:   `{"name":"ok"} {}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "missing track IDs",
			giveMethod: http.MethodPost,
			givePath:   _playlistURL + "/tracks",
			giveBody:   `{}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "invalid track JSON",
			giveMethod: http.MethodPost,
			givePath:   _playlistURL + "/tracks",
			giveBody:   `{"track_ids":false}`,
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "body too large",
			giveMethod: http.MethodPost,
			givePath:   _playlistURL + "/tracks",
			giveBody:   `{"track_ids":["` + strings.Repeat("x", 1<<20) + `"]}`,
			wantStatus: http.StatusRequestEntityTooLarge,
		},
		{
			name:       "invalid track ID",
			giveMethod: http.MethodDelete,
			givePath:   _playlistURL + "/tracks/bad",
			wantStatus: http.StatusNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repositoryStub{}
			req := signedPlaylistRequest(tt.giveMethod, tt.givePath, strings.NewReader(tt.giveBody))
			req.Header.Set("Content-Type", "application/json")
			result := servePlaylist(playlistRoutes(repo, nil), req)
			checkPlaylistStatus(t, result, tt.wantStatus)
			if len(repo.calls) != 0 {
				t.Fatalf("invalid request reached the repository: %+v", repo.calls)
			}
		})
	}
}

func TestPlaylistMultipartWithoutCover(t *testing.T) {
	repo := &repositoryStub{}
	result := createPlaylistWithCover(t, repo, nil)
	checkPlaylistStatus(t, result, http.StatusCreated)
	checkPlaylistCall(t, repo, repositoryCall{
		action: "save",
		input:  models.PlaylistInput{Name: "Title"},
	})
}

func TestPlaylistMultipartInvalidCover(t *testing.T) {
	tests := []struct {
		name       string
		giveCover  []byte
		wantStatus int
	}{
		{
			name:       "unreadable image",
			giveCover:  []byte("not an image"),
			wantStatus: http.StatusBadRequest,
		},
		{
			name:       "cover too large",
			giveCover:  make([]byte, _coverLimit+1),
			wantStatus: http.StatusRequestEntityTooLarge,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := &repositoryStub{}
			result := createPlaylistWithCover(t, repo, tt.giveCover)
			checkPlaylistStatus(t, result, tt.wantStatus)
			if len(repo.calls) != 0 {
				t.Fatalf("invalid cover reached the repository: %+v", repo.calls)
			}
		})
	}
}

func createPlaylistWithCover(
	t *testing.T,
	repo Repository,
	cover []byte,
) *httptest.ResponseRecorder {
	t.Helper()
	contentType, input := multipartPlaylist(t, map[string]string{"name": "Title"}, cover)
	req := signedPlaylistRequest(http.MethodPost, _playlistsURL, input)
	req.Header.Set("Content-Type", contentType)
	return servePlaylist(playlistRoutes(repo, nil), req)
}

func TestPlaylistCoverResponse(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(path, []byte("cover bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := &repositoryStub{}
	blobs := openCover(func(key string) (*os.File, error) {
		if key != "covers/cover-1" {
			t.Fatalf("unexpected storage key %q", key)
		}
		return os.Open(path)
	})
	req := signedPlaylistRequest(http.MethodGet, _coverURL, nil)
	result := servePlaylist(playlistRoutes(repo, blobs), req)
	checkPlaylistStatus(t, result, http.StatusOK)
	checkPlaylistCall(t, repo, repositoryCall{
		action: "cover",
		id:     "playlist-1",
		fileID: "cover-1",
	})
	if result.Body.String() != "cover bytes" || result.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("unexpected cover response: %v, %s", result.Header(), result.Body)
	}
}

func TestPlaylistCoverMissingBlob(t *testing.T) {
	repo := &repositoryStub{}
	blobs := openCover(func(key string) (*os.File, error) {
		if key != "covers/cover-1" {
			t.Fatalf("unexpected storage key %q", key)
		}
		return nil, os.ErrNotExist
	})
	req := signedPlaylistRequest(http.MethodGet, _coverURL, nil)
	result := servePlaylist(playlistRoutes(repo, blobs), req)
	checkPlaylistStatus(t, result, http.StatusNotFound)
	checkPlaylistCall(t, repo, repositoryCall{
		action: "cover",
		id:     "playlist-1",
		fileID: "cover-1",
	})
}

func TestPlaylistRepositoryErrors(t *testing.T) {
	tests := []struct {
		giveMethod string
		givePath   string
		giveBody   string
		giveError  error
		wantStatus int
	}{
		{
			giveMethod: http.MethodGet,
			givePath:   _playlistsURL,
			giveError:  errors.New("repository unavailable"),
			wantStatus: http.StatusInternalServerError,
		},
		{
			giveMethod: http.MethodGet,
			givePath:   _playlistURL,
			giveError:  models.ErrPlaylistNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			giveMethod: http.MethodPut,
			givePath:   _playlistURL,
			giveBody:   `{"name":"Evening"}`,
			giveError:  models.ErrPlaylistNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			giveMethod: http.MethodDelete,
			givePath:   _playlistURL,
			giveError:  models.ErrPlaylistNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			giveMethod: http.MethodPost,
			givePath:   _playlistURL + "/tracks",
			giveBody:   `{"track_ids":["` + _trackID + `"]}`,
			giveError:  models.ErrTrackNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			giveMethod: http.MethodGet,
			givePath:   _coverURL,
			giveError:  models.ErrMediaFileNotFound,
			wantStatus: http.StatusNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.giveMethod+" "+tt.givePath, func(t *testing.T) {
			repo := &repositoryStub{err: tt.giveError}
			req := signedPlaylistRequest(tt.giveMethod, tt.givePath, strings.NewReader(tt.giveBody))
			req.Header.Set("Content-Type", "application/json")
			result := servePlaylist(playlistRoutes(repo, nil), req)
			checkPlaylistStatus(t, result, tt.wantStatus)
			if len(repo.calls) != 1 || repo.calls[0].owner != _ownerID {
				t.Fatalf("unexpected calls: %+v", repo.calls)
			}
		})
	}
}

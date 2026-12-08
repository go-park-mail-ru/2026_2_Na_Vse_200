package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/handlers/home"
	"2026_2_Na_Vse_200/internal/delivery/handlers/music"
	"2026_2_Na_Vse_200/internal/delivery/response"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/catalog"
)

func TestSearchPagination(t *testing.T) {
	api := newMusicTestAPI(musicRepositoryStub{
		search: func(_ context.Context, query models.SearchQuery) (models.SearchResult, error) {
			want := models.SearchQuery{Text: "лес", Kind: models.SearchAll, Limit: 2, Offset: 3}
			if query != want {
				t.Errorf("search query = %+v, want %+v", query, want)
			}
			return models.SearchResult{
				Tracks:  []models.Track{{ID: "track-1"}, {ID: "track-2"}},
				Artists: []models.Artist{{ID: "artist-1"}},
			}, nil
		},
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=+%D0%BB%D0%B5%D1%81+&limit=1&offset=3", nil)
	recorder := httptest.NewRecorder()
	api.Routes().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", recorder.Code, recorder.Body)
	}
	var body searchResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Tracks) != 1 || body.Tracks[0].ID != "track-1" ||
		len(body.Artists) != 1 || body.Artists[0].ID != "artist-1" || body.Albums == nil || len(body.Albums) != 0 {
		t.Fatalf("unexpected search results: %+v", body)
	}
	if len(body.HasMore) != 3 || !body.HasMore["tracks"] || body.HasMore["artists"] || body.HasMore["albums"] {
		t.Errorf("unexpected pagination flags: %v", body.HasMore)
	}
}

func TestSearchValidation(t *testing.T) {
	tests := []struct {
		name        string
		queryString string
		wantStatus  int
		wantError   string
		wantQuery   *models.SearchQuery
	}{
		{name: "unknown type", queryString: "?type=playlists", wantStatus: http.StatusBadRequest, wantError: models.CodeValidationFailed},
		{name: "unknown type with invalid limit", queryString: "?type=playlists&limit=bad", wantStatus: http.StatusBadRequest, wantError: models.CodeValidationFailed},
		{name: "invalid limit", queryString: "?limit=bad", wantStatus: http.StatusBadRequest, wantError: "invalid_pagination"},
		{name: "negative offset", queryString: "?offset=-1", wantStatus: http.StatusBadRequest, wantError: "invalid_pagination"},
		{name: "empty search", queryString: "?q=++", wantStatus: http.StatusOK},
		{
			name:        "empty tracks search reaches repository",
			queryString: "?type=tracks",
			wantStatus:  http.StatusInternalServerError,
			wantError:   models.CodeInternal,
			wantQuery:   &models.SearchQuery{Kind: models.SearchTracks, Limit: 21},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			searchCalls := 0
			api := newMusicTestAPI(musicRepositoryStub{
				search: func(_ context.Context, query models.SearchQuery) (models.SearchResult, error) {
					searchCalls++
					if tt.wantQuery == nil || query != *tt.wantQuery {
						t.Errorf("unexpected repository query: %+v, want %v", query, tt.wantQuery)
					}
					return models.SearchResult{}, errors.New("catalog unavailable")
				},
			})
			recorder := httptest.NewRecorder()
			api.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/search"+tt.queryString, nil))
			if recorder.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, tt.wantStatus, recorder.Body)
			}
			if tt.wantQuery != nil && searchCalls != 1 {
				t.Errorf("repository calls = %d, want 1", searchCalls)
			}
			if tt.wantError != "" {
				checkMusicError(t, recorder, tt.wantError)
				return
			}
			var body searchResponse
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Tracks == nil || body.Artists == nil || body.Albums == nil ||
				len(body.Tracks)+len(body.Artists)+len(body.Albums) != 0 {
				t.Errorf("expected empty result arrays, got %+v", body)
			}
		})
	}
}

func TestAlbumRoute(t *testing.T) {
	const albumID = "11111111-1111-4111-8111-111111111111"
	tests := []struct {
		name       string
		id         string
		repoError  error
		wantStatus int
		wantError  string
	}{
		{name: "album with ordered tracks", id: albumID, wantStatus: http.StatusOK},
		{name: "invalid ID", id: "invalid", wantStatus: http.StatusNotFound, wantError: models.CodeNotFound},
		{name: "missing album", id: albumID, repoError: models.ErrAlbumNotFound, wantStatus: http.StatusNotFound, wantError: models.CodeNotFound},
		{name: "repository failure", id: albumID, repoError: errors.New("catalog unavailable"), wantStatus: http.StatusInternalServerError, wantError: models.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := newMusicTestAPI(musicRepositoryStub{
				album: func(_ context.Context, id models.AlbumID) (models.AlbumPage, error) {
					if tt.id != albumID || id != albumID {
						t.Errorf("unexpected repository album ID: %q", id)
					}
					return models.AlbumPage{
						Album:  models.Album{ID: id, Title: "Этажи"},
						Tracks: []models.Track{{ID: "track-2"}, {ID: "track-1"}},
					}, tt.repoError
				},
			})
			recorder := httptest.NewRecorder()
			api.Routes().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/albums/"+tt.id, nil))
			if recorder.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body = %s", recorder.Code, tt.wantStatus, recorder.Body)
			}
			if tt.wantError != "" {
				checkMusicError(t, recorder, tt.wantError)
				return
			}
			var body struct {
				home.AlbumResponse

				Tracks []home.TrackResponse `json:"tracks"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.ID != albumID || body.Title != "Этажи" ||
				len(body.Tracks) != 2 || body.Tracks[0].ID != "track-2" || body.Tracks[1].ID != "track-1" {
				t.Errorf("unexpected album response: %+v", body)
			}
		})
	}
}

type searchResponse struct {
	Tracks  []home.TrackResponse  `json:"tracks"`
	Artists []home.ArtistResponse `json:"artists"`
	Albums  []home.AlbumResponse  `json:"albums"`
	HasMore map[string]bool       `json:"has_more"`
}

type musicRepositoryStub struct {
	search func(context.Context, models.SearchQuery) (models.SearchResult, error)
	album  func(context.Context, models.AlbumID) (models.AlbumPage, error)
}

func newMusicTestAPI(repo musicRepositoryStub) *API {
	return New(&config.Config{}, &Deps{Music: music.New(catalog.NewSearch(repo), repo)})
}

func (s musicRepositoryStub) Search(ctx context.Context, query models.SearchQuery) (models.SearchResult, error) {
	return s.search(ctx, query)
}

func (s musicRepositoryStub) Album(ctx context.Context, id models.AlbumID) (models.AlbumPage, error) {
	return s.album(ctx, id)
}

func checkMusicError(t *testing.T, recorder *httptest.ResponseRecorder, want string) {
	t.Helper()
	var body response.ErrorResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != want {
		t.Errorf("error code = %q, want %q", body.Error.Code, want)
	}
}

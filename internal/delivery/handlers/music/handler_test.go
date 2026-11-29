package music

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"testing"

	"2026_2_Na_Vse_200/internal/models"
)

type catalogStub struct {
	search func(models.SearchQuery) (models.SearchResult, error)
	album  func(models.AlbumID) (models.AlbumPage, error)
}

func (s catalogStub) Search(
	_ context.Context,
	query models.SearchQuery,
) (models.SearchResult, error) {
	return s.search(query)
}

func (s catalogStub) Album(_ context.Context, id models.AlbumID) (models.AlbumPage, error) {
	return s.album(id)
}

func TestSearchPagination(t *testing.T) {
	repo := catalogStub{search: func(query models.SearchQuery) (models.SearchResult, error) {
		want := models.SearchQuery{Text: "Кино", Kind: models.SearchAll, Limit: 2, Offset: 3}
		if query != want {
			t.Fatalf("query = %+v, want %+v", query, want)
		}
		return models.SearchResult{
			Tracks:  []models.Track{{ID: "t1", Title: "First"}, {ID: "t2", Title: "Second"}},
			Artists: []models.Artist{{ID: "a1", Name: "Band"}},
			Albums:  []models.Album{{ID: "r1", Title: "Record"}, {ID: "r2", Title: "Another"}},
		}, nil
	}}
	w := httptest.NewRecorder()
	query := url.Values{"q": {" Кино "}, "limit": {"1"}, "offset": {"3"}}
	New(repo).Search(w, httptest.NewRequest(http.MethodGet, "/api/v1/search?"+query.Encode(), nil))
	var result struct {
		Tracks []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"tracks"`
		Artists []struct {
			Name string `json:"name"`
		} `json:"artists"`
		Albums []struct {
			Title string `json:"title"`
		} `json:"albums"`
		HasMore map[string]bool `json:"has_more"`
	}
	if w.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	wantMore := map[string]bool{"tracks": true, "artists": false, "albums": true}
	if len(result.Tracks) != 1 || result.Tracks[0].ID != "t1" || result.Tracks[0].Title != "First" ||
		len(result.Artists) != 1 || result.Artists[0].Name != "Band" ||
		len(result.Albums) != 1 || result.Albums[0].Title != "Record" ||
		!reflect.DeepEqual(result.HasMore, wantMore) {
		t.Fatalf("unexpected search response: %s", w.Body)
	}
}

func TestSearchRejectsInvalidParameters(t *testing.T) {
	tests := []struct {
		name      string
		giveQuery string
		wantCode  string
	}{
		{name: "invalid type", giveQuery: "type=playlist", wantCode: models.CodeValidationFailed},
		{name: "non-numeric limit", giveQuery: "limit=one", wantCode: "invalid_pagination"},
		{name: "limit out of bounds", giveQuery: "limit=101", wantCode: "invalid_pagination"},
		{name: "negative offset", giveQuery: "offset=-1", wantCode: "invalid_pagination"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodGet, "/api/v1/search?"+tt.giveQuery, nil)
			New(catalogStub{}).Search(w, req)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("HTTP %d: %s", w.Code, w.Body)
			}
			var result struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if result.Error.Code != tt.wantCode {
				t.Fatalf("error code = %q, want %q", result.Error.Code, tt.wantCode)
			}
		})
	}
}

func TestSearchBlankQuery(t *testing.T) {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search", nil)
	New(catalogStub{}).Search(w, req)
	checkEmptySearch(t, w)
}

func TestSearchBlankQueryWithTrackSelector(t *testing.T) {
	called := false
	repo := catalogStub{search: func(query models.SearchQuery) (models.SearchResult, error) {
		called = true
		want := models.SearchQuery{Kind: models.SearchTracks, Limit: 21}
		if query != want {
			t.Fatalf("query = %+v, want %+v", query, want)
		}
		return models.SearchResult{}, nil
	}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/search?type=tracks", nil)
	New(repo).Search(w, req)
	if !called {
		t.Fatal("track selector did not query the catalog")
	}
	checkEmptySearch(t, w)
}

func checkEmptySearch(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body)
	}
	var result struct {
		Tracks  []json.RawMessage `json:"tracks"`
		Artists []json.RawMessage `json:"artists"`
		Albums  []json.RawMessage `json:"albums"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Tracks == nil || result.Artists == nil || result.Albums == nil ||
		len(result.Tracks)+len(result.Artists)+len(result.Albums) != 0 {
		t.Fatalf("expected empty arrays, got %s", w.Body)
	}
}

func TestSearchRepositoryError(t *testing.T) {
	repo := catalogStub{search: func(models.SearchQuery) (models.SearchResult, error) {
		return models.SearchResult{}, errors.New("search unavailable")
	}}
	w := httptest.NewRecorder()
	New(repo).Search(w, httptest.NewRequest(http.MethodGet, "/api/v1/search?q=track", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body)
	}
}

const _albumID = "11111111-1111-4111-8111-111111111111"

func TestAlbumResponse(t *testing.T) {
	repo := catalogStub{album: func(id models.AlbumID) (models.AlbumPage, error) {
		if id != _albumID {
			t.Fatalf("album ID = %q, want %q", id, _albumID)
		}
		return models.AlbumPage{
			Album:  models.Album{ID: id, Title: "Record"},
			Tracks: []models.Track{{ID: "t1", Title: "First"}, {ID: "t2", Title: "Second"}},
		}, nil
	}}
	w := requestAlbum(repo, _albumID)
	if w.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body)
	}
	var result struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Tracks []struct {
			ID string `json:"id"`
		} `json:"tracks"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.ID != _albumID || result.Title != "Record" ||
		len(result.Tracks) != 2 || result.Tracks[0].ID != "t1" || result.Tracks[1].ID != "t2" {
		t.Fatalf("unexpected album response: %s", w.Body)
	}
}

func TestAlbumInvalidID(t *testing.T) {
	w := requestAlbum(catalogStub{}, "invalid")
	if w.Code != http.StatusNotFound {
		t.Fatalf("HTTP %d: %s", w.Code, w.Body)
	}
}

func TestAlbumRepositoryErrors(t *testing.T) {
	tests := []struct {
		name       string
		giveError  error
		wantStatus int
	}{
		{
			name:       "missing",
			giveError:  models.ErrAlbumNotFound,
			wantStatus: http.StatusNotFound,
		},
		{
			name:       "repository unavailable",
			giveError:  errors.New("database unavailable"),
			wantStatus: http.StatusInternalServerError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			repo := catalogStub{album: func(id models.AlbumID) (models.AlbumPage, error) {
				called = true
				if id != _albumID {
					t.Fatalf("album ID = %q, want %q", id, _albumID)
				}
				return models.AlbumPage{}, tt.giveError
			}}
			w := requestAlbum(repo, _albumID)
			if w.Code != tt.wantStatus {
				t.Fatalf("HTTP %d, want %d: %s", w.Code, tt.wantStatus, w.Body)
			}
			if !called {
				t.Fatal("request did not reach the repository")
			}
		})
	}
}

func requestAlbum(repo Repository, id string) *httptest.ResponseRecorder {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/albums/{id}", New(repo).Album)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/albums/"+id, nil))
	return w
}

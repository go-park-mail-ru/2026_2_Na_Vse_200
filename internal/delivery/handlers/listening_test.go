package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"uuid"

	authapi "2026_2_Na_Vse_200/internal/delivery/handlers/auth"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/security"
	listeningusecase "2026_2_Na_Vse_200/internal/usecase/listening"
	"2026_2_Na_Vse_200/pkg/models"
)

type listeningAuth struct {
	authapi.Usecase
	owner models.UserID
}

func (a listeningAuth) SessionByID(_ context.Context, id models.SessionID) (models.Session, error) {
	if id != "test-session" {
		return models.Session{}, models.ErrSessionNotFound
	}
	return models.Session{UserID: a.owner}, nil
}

type listeningStore struct {
	event models.ListeningEvent
	err   error
	owner models.UserID
}

func (s *listeningStore) Record(_ context.Context, event models.ListeningEvent) error {
	s.event = event
	return s.err
}

func (s *listeningStore) Stats(_ context.Context, userID models.UserID, _, _ time.Time, _ string) (models.ListeningStats, error) {
	s.owner = userID
	return models.ListeningStats{}, nil
}

func TestListeningRoutes(t *testing.T) {
	owner := models.UserID(uuid.New().String())
	store := &listeningStore{}
	api := New(&testConfig, &Deps{Auth: listeningAuth{owner: owner}, Listening: listeningusecase.New(store)})
	handler := middleware.WithCSRF(api.Routes())
	token, err := security.NewCSRFToken()
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path, body string, auth, csrf bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if auth {
			req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "test-session"})
		}
		if csrf {
			req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: token})
			req.Header.Set(security.CSRFHeaderName, token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	const eventsPath = "/api/v1/listening/events"
	const profilePath = "/api/v1/users/me/music-profile"
	playbackID, trackID := uuid.New().String(), uuid.New().String()
	body := fmt.Sprintf(`{"playback_id":%q,"track_id":%q,"started_at":%q,"listened_ms":45000}`,
		playbackID, trackID, time.Now().Add(-time.Minute).UTC().Format(time.RFC3339))
	for _, tc := range []struct {
		name, method, path, body string
		auth, csrf               bool
		storeErr                 error
		status                   int
	}{
		{"profile unauthorized", "GET", profilePath, "", false, false, nil, 401},
		{"record unauthorized", "POST", eventsPath, body, false, true, nil, 401},
		{"missing csrf", "POST", eventsPath, body, true, false, nil, 403},
		{"invalid json", "POST", eventsPath, "{", true, true, nil, 400},
		{"invalid fields", "POST", eventsPath, `{}`, true, true, nil, 400},
		{"too large", "POST", eventsPath, strings.Repeat(" ", 4097), true, true, nil, 413},
		{"track not found", "POST", eventsPath, body, true, true, models.ErrTrackNotFound, 404},
		{"conflict", "POST", eventsPath, body, true, true, models.ErrListeningConflict, 409},
		{"saved", "POST", eventsPath, body, true, true, nil, 204},
		{"invalid timezone", "GET", profilePath + "?timezone=bad", "", true, false, nil, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store.err = tc.storeErr
			w := send(tc.method, tc.path, tc.body, tc.auth, tc.csrf)
			if w.Code != tc.status {
				t.Fatalf("HTTP %d, want %d: %s", w.Code, tc.status, w.Body.String())
			}
			if tc.status == 204 && w.Body.Len() != 0 {
				t.Fatalf("204 body: %s", w.Body.String())
			}
		})
	}
	if store.event.AccountID != owner || string(store.event.ID) != playbackID || store.event.ListenedMS != 45000 {
		t.Fatalf("recorded event: %+v", store.event)
	}
	w := send("GET", profilePath+"?timezone=Europe%2FMoscow", "", true, false)
	if w.Code != 200 || store.owner != owner || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("profile: HTTP %d, owner %s, headers %v", w.Code, store.owner, w.Header())
	}
	var profile struct {
		PeriodDays   int               `json:"period_days"`
		ListenerType *struct{}         `json:"listener_type"`
		TopTracks    []json.RawMessage `json:"top_tracks"`
		TopArtists   []json.RawMessage `json:"top_artists"`
		ByWeekday    []json.RawMessage `json:"by_weekday"`
		ByTimeOfDay  []json.RawMessage `json:"by_time_of_day"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &profile); err != nil {
		t.Fatal(err)
	}
	if profile.PeriodDays != 30 || profile.ListenerType != nil || profile.TopTracks == nil || profile.TopArtists == nil || len(profile.ByWeekday) != 7 || len(profile.ByTimeOfDay) != 4 {
		t.Fatalf("unexpected empty profile: %s", w.Body.String())
	}
}

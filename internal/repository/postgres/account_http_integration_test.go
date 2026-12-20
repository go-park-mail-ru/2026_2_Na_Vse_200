package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authrepo "2026_2_Na_Vse_200/auth-microservice/repository"
	"2026_2_Na_Vse_200/auth-microservice/sessions"
	"2026_2_Na_Vse_200/internal/auth"
	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/handlers"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/repository/postgres"
	"2026_2_Na_Vse_200/internal/security"
	"2026_2_Na_Vse_200/internal/usecase/account"
	authusecase "2026_2_Na_Vse_200/internal/usecase/auth"
	"2026_2_Na_Vse_200/pkg/models"
)

type accountTestSessions struct{ manager *sessions.SessionManager }

func (s accountTestSessions) CreateSession(ctx context.Context, id models.UserID, version int64) (models.Session, error) {
	value, err := s.manager.CreateSession(ctx, sessions.UserID(id), version)
	if errors.Is(err, sessions.ErrCredentialsChanged) {
		return models.Session{}, authusecase.ErrInvalidCredentials
	}
	return models.Session{ID: models.SessionID(value.ID), UserID: models.UserID(value.UserID), ExpiresAt: value.ExpiresAt}, err
}

func (s accountTestSessions) GetSession(ctx context.Context, id models.SessionID) (models.Session, error) {
	value, err := s.manager.GetSession(ctx, sessions.SessionID(id))
	if errors.Is(err, sessions.ErrSessionRevoked) || errors.Is(err, sessions.ErrSessionNotFound) || errors.Is(err, sessions.ErrSessionExpired) {
		return models.Session{}, models.ErrSessionNotFound
	}
	return models.Session{ID: models.SessionID(value.ID), UserID: models.UserID(value.UserID), ExpiresAt: value.ExpiresAt}, err
}

func (s accountTestSessions) DeleteSession(ctx context.Context, id models.SessionID) error {
	return s.manager.DeleteSession(ctx, sessions.SessionID(id))
}

func TestAccountHTTPCornerCases(t *testing.T) {
	pool, _ := sessionTestDatabase(t)
	users := postgres.NewUserRepo(pool)
	manager := sessions.NewSessionManager(authrepo.NewSessionRepo(pool), sessions.NewSessionID, time.Now, time.Hour)
	store := accountTestSessions{manager: manager}
	hasher := auth.NewBcryptHasherWithCost(auth.MinCost)
	handler := middleware.WithCSRF(handlers.New(&config.Config{SessionTTL: time.Hour}, &handlers.Deps{
		Auth:    authusecase.NewAuthUsecase(users, store, hasher),
		Account: account.NewAccountUsecase(users, users, hasher),
		CheckProfileAccess: func(ctx context.Context, id models.SessionID, target models.UserID) error {
			session, err := store.GetSession(ctx, id)
			if errors.Is(err, models.ErrSessionNotFound) {
				return models.ErrUnauthorized
			}
			if err != nil {
				return err
			}
			if session.UserID != target {
				return models.ErrForbidden
			}
			return nil
		},
	}).Routes())
	token, err := security.NewCSRFToken()
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, body string, session *http.Cookie, csrf bool, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if session != nil {
			r.AddCookie(session)
		}
		if csrf {
			r.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: token})
			r.Header.Set(security.CSRFHeaderName, token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("%s %s: статус %d, ожидался %d; %s", method, path, w.Code, want, w.Body.String())
		}
		return w
	}
	signup := request("POST", "/api/v1/auth/signup", "{\"email\":\"corner@example.test\",\"display_name\":\"Тест\",\"password\":\"Old12345\xff\"}", nil, true, http.StatusCreated)
	var user struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(signup.Body.Bytes(), &user); err != nil || user.ID == "" {
		t.Fatalf("регистрация: %v", err)
	}
	var oldSession *http.Cookie
	for _, cookie := range signup.Result().Cookies() {
		if cookie.Name == "session_id" {
			oldSession = cookie
		}
	}
	if oldSession == nil {
		t.Fatal("нет сессии после регистрации")
	}
	path := "/api/v1/users/" + user.ID + "/password"
	before, err := users.GetByID(t.Context(), models.UserID(user.ID))
	if err != nil {
		t.Fatal(err)
	}
	validBody := "{\"current_password\":\"Old12345\xff\",\"new_password\":\"" + "A1" + strings.Repeat("x", 67) + "\xff\"}"
	request("PUT", path, validBody, oldSession, false, http.StatusForbidden)
	request("PUT", path, validBody+" {}", oldSession, true, http.StatusBadRequest)
	request("PUT", path, "{\"current_password\":\"Old12345\xff\",\"new_password\":\""+"A1"+strings.Repeat("x", 67)+"\xff\xfe\"}", oldSession, true, http.StatusBadRequest)
	request("PUT", path, `{"current_password":"incorrect123","new_password":"New12345"}`, oldSession, true, http.StatusBadRequest)
	unchanged, err := users.GetByID(t.Context(), models.UserID(user.ID))
	if err != nil || unchanged.CredentialVersion != before.CredentialVersion || unchanged.PasswordHash != before.PasswordHash {
		t.Fatalf("неуспешная смена изменила учётные данные: %v", err)
	}
	request("PUT", path, validBody, oldSession, true, http.StatusNoContent)
	changed, err := users.GetByID(t.Context(), models.UserID(user.ID))
	if err != nil || changed.CredentialVersion != before.CredentialVersion+1 || changed.PasswordHash == before.PasswordHash {
		t.Fatalf("хеш или версия учётных данных не обновились: %v", err)
	}
	request("GET", "/api/v1/auth/me", "", oldSession, false, http.StatusUnauthorized)
	request("POST", "/api/v1/auth/login", "{\"email\":\"corner@example.test\",\"password\":\"Old12345\xff\"}", nil, true, http.StatusUnauthorized)
	password := "A1" + strings.Repeat("x", 67)
	login := request("POST", "/api/v1/auth/login", "{\"email\":\"corner@example.test\",\"password\":\""+password+"\xff\"}", nil, true, http.StatusOK)
	request("POST", "/api/v1/auth/login", `{"email":"corner@example.test","password":"`+password+`\ufffd"}`, nil, true, http.StatusOK)
	request("POST", "/api/v1/auth/login", `{"email":"corner@example.test","password":"`+password+`\ufffdX"}`, nil, true, http.StatusUnauthorized)
	request("POST", "/api/v1/auth/login", `{"email":"corner\u0000@example.test","password":"Old12345"}`, nil, true, http.StatusBadRequest)
	var currentSession *http.Cookie
	for _, cookie := range login.Result().Cookies() {
		if cookie.Name == "session_id" {
			currentSession = cookie
		}
	}
	if currentSession == nil {
		t.Fatal("нет сессии после входа с новым паролем")
	}
	type passwordResult struct {
		password string
		status   int
	}
	results := make(chan passwordResult, 2)
	for _, next := range []string{"RacePass1", "RacePass2"} {
		go func() {
			body := `{"current_password":"` + password + `\ufffd","new_password":"` + next + `"}`
			r := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			r.AddCookie(currentSession)
			r.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: token})
			r.Header.Set(security.CSRFHeaderName, token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			results <- passwordResult{password: next, status: w.Code}
		}()
	}
	var winner string
	for range 2 {
		result := <-results
		switch result.status {
		case http.StatusNoContent:
			if winner != "" {
				t.Fatal("две конкурентные смены пароля успешно завершились")
			}
			winner = result.password
		case http.StatusBadRequest, http.StatusUnauthorized:
		default:
			t.Fatalf("конкурентная смена: неожиданный статус %d", result.status)
		}
	}
	if winner == "" {
		t.Fatal("ни одна конкурентная смена пароля не завершилась успешно")
	}
	final, err := users.GetByID(t.Context(), models.UserID(user.ID))
	if err != nil || final.CredentialVersion != changed.CredentialVersion+1 {
		t.Fatalf("версия учётных данных после конкуренции: %v", err)
	}
	request("POST", "/api/v1/auth/login", `{"email":"corner@example.test","password":"`+winner+`"}`, nil, true, http.StatusOK)
}

package profile

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/pkg/models"
)

const ownerID = "77777777-0000-4000-8000-000000000001"

func checkAccountOwner(_ context.Context, _ models.SessionID, id models.UserID) error {
	if id != ownerID {
		return models.ErrForbidden
	}
	return nil
}

type accountUsecaseStub struct {
	calls int
	err   error
}

func (s *accountUsecaseStub) ChangeEmail(_ context.Context, _, id models.UserID, _, email string) (models.User, error) {
	s.calls++
	return models.User{ID: id, Email: email, DisplayName: "Name"}, s.err
}
func (s *accountUsecaseStub) ChangePassword(context.Context, models.UserID, models.UserID, string, string) error {
	s.calls++
	return s.err
}
func (s *accountUsecaseStub) Delete(context.Context, models.UserID, models.UserID, string) error {
	s.calls++
	return s.err
}

func TestAccountHTTP(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body string
		auth                     bool
		err                      error
		status, calls            int
	}{
		{"email", "PUT", "/email", `{"current_password":"Old12345","email":"new@example.test"}`, true, nil, 200, 1},
		{"password", "PUT", "/password", `{"current_password":"Old12345","new_password":"New12345"}`, true, nil, 204, 1},
		{"delete", "DELETE", "", `{"current_password":"Old12345"}`, true, nil, 204, 1},
		{"guest", "DELETE", "", `{}`, false, nil, 401, 0},
		{"wrong password", "PUT", "/password", `{}`, true, models.ErrCurrentPassword, 400, 1},
		{"duplicate email", "PUT", "/email", `{}`, true, models.ErrEmailTaken, 409, 1},
		{"bad JSON", "DELETE", "", `{`, true, nil, 400, 0},
		{"trailing JSON", "DELETE", "", `{} {}`, true, nil, 400, 0},
		{"unknown field", "DELETE", "", `{"password":"wrong-name"}`, true, nil, 400, 0},
		{"unknown field with invalid UTF-8", "DELETE", "", "{\"current_password\":\"Old12345\xff\",\"unknown\":true}", true, nil, 400, 0},
		{"trailing JSON with invalid UTF-8", "DELETE", "", "{\"current_password\":\"Old12345\xff\"} {}", true, nil, 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stub := &accountUsecaseStub{err: tc.err}
			h := NewAccountHandler(stub, &config.Config{CookieSecure: true}, checkAccountOwner)
			mux := http.NewServeMux()
			mux.HandleFunc("PUT /users/{id}/email", h.ChangeEmail)
			mux.HandleFunc("PUT /users/{id}/password", h.ChangePassword)
			mux.HandleFunc("DELETE /users/{id}", h.Delete)
			protected := middleware.WithAuth("session_id", func(context.Context, models.SessionID) (models.Session, error) {
				return models.Session{UserID: ownerID, ExpiresAt: time.Now().Add(time.Hour)}, nil
			})(mux)
			r := httptest.NewRequest(tc.method, "/users/"+ownerID+tc.path, strings.NewReader(tc.body))
			if tc.auth {
				r.AddCookie(&http.Cookie{Name: "session_id", Value: "test"})
			}
			w := httptest.NewRecorder()
			protected.ServeHTTP(w, r)
			if w.Code != tc.status || stub.calls != tc.calls {
				t.Fatalf("status=%d calls=%d body=%s", w.Code, stub.calls, w.Body.String())
			}
			if tc.status == 204 {
				cookies := w.Result().Cookies()
				if len(cookies) != 1 || cookies[0].MaxAge != -1 || !cookies[0].HttpOnly || !cookies[0].Secure {
					t.Fatal("session cookie not cleared")
				}
			}
		})
	}
}

func TestDecodeAccountRequestUnicode(t *testing.T) {
	for _, test := range []struct {
		name string
		body string
		want accountRequest
	}{
		{
			name: "invalid bytes in all fields",
			body: "{\"current_password\":\"Old12345\xff\",\"new_password\":\"New12345\xff\xfe\",\"email\":\"a\xffb@example.test\"}",
			want: accountRequest{CurrentPassword: "Old12345\uFFFD", NewPassword: "New12345\uFFFD\uFFFD", Email: "a\uFFFDb@example.test"},
		},
		{
			name: "escaped Unicode",
			body: `{"current_password":"Old12345\ud800","new_password":"New12345\ud83c\udfb5","email":"a\u0062@example.test"}`,
			want: accountRequest{CurrentPassword: "Old12345\uFFFD", NewPassword: "New12345🎵", Email: "ab@example.test"},
		},
		{
			name: "valid UTF-8",
			body: `{"current_password":"Пароль123","new_password":"Новый123","email":"user@example.test"}`,
			want: accountRequest{CurrentPassword: "Пароль123", NewPassword: "Новый123", Email: "user@example.test"},
		},
		{
			name: "case-insensitive field names in JSON order",
			body: `{"current_password":"Old12345","CURRENT_PASSWORD":"Other12345","NEW_PASSWORD":"New12345"}`,
			want: accountRequest{CurrentPassword: "Other12345", NewPassword: "New12345"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var got accountRequest
			if err := decodeAccountRequest(strings.NewReader(test.body), &got); err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatal("поля запроса декодированы иначе, чем ожидалось")
			}
		})
	}
}

func TestAccountChangesRequireCSRF(t *testing.T) {
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		stub := &accountUsecaseStub{}
		h := NewAccountHandler(stub, &config.Config{}, checkAccountOwner)
		mux := http.NewServeMux()
		mux.HandleFunc("PUT /users/{id}/email", h.ChangeEmail)
		mux.HandleFunc("DELETE /users/{id}", h.Delete)
		protected := middleware.WithCSRF(middleware.WithAuth("session_id", func(context.Context, models.SessionID) (models.Session, error) {
			return models.Session{UserID: ownerID}, nil
		})(mux))
		path := "/users/" + ownerID
		if method == http.MethodPut {
			path += "/email"
		}
		for _, token := range []string{"", "valid-token"} {
			r := httptest.NewRequest(method, path, strings.NewReader(`{"current_password":"Old12345","email":"new@example.test"}`))
			r.AddCookie(&http.Cookie{Name: "session_id", Value: "test"})
			r.AddCookie(&http.Cookie{Name: "csrf_token", Value: "valid-token"})
			r.Header.Set("X-CSRF-Token", token)
			w := httptest.NewRecorder()
			protected.ServeHTTP(w, r)
			if token == "" {
				if w.Code != 403 || stub.calls != 0 {
					t.Fatalf("CSRF check failed: %d %d", w.Code, stub.calls)
				}
			} else if w.Code >= 300 || stub.calls != 1 {
				t.Fatalf("valid CSRF rejected: %d %s", w.Code, w.Body.String())
			}
		}
	}
}

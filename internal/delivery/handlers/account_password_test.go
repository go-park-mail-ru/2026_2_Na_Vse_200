package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"2026_2_Na_Vse_200/internal/auth"
	"2026_2_Na_Vse_200/internal/usecase/account"
	authusecase "2026_2_Na_Vse_200/internal/usecase/auth"
	"2026_2_Na_Vse_200/pkg/models"
)

type passwordChangeRepo struct {
	account.Repository
	users *authUsersFixture
}

func (r passwordChangeRepo) ChangePassword(_ context.Context, id models.UserID, previousHash, nextHash string) error {
	for i, user := range r.users.users {
		if user.ID == id {
			if user.PasswordHash != previousHash {
				return models.ErrCurrentPassword
			}
			user.PasswordHash = nextHash
			user.CredentialVersion++
			r.users.users[i] = user
			return nil
		}
	}
	return models.ErrUserNotFound
}

func TestPasswordChangeAndLoginWithInvalidUTF8(t *testing.T) {
	users := &authUsersFixture{}
	sessions := &authSessionsFixture{}
	hasher := auth.NewBcryptHasherWithCost(auth.MinCost)
	handler := New(&testConfig, &Deps{
		Auth:    authusecase.NewAuthUsecase(users, sessions, hasher),
		Account: account.NewAccountUsecase(users, passwordChangeRepo{users: users}, hasher),
		CheckProfileAccess: func(ctx context.Context, sessionID models.SessionID, target models.UserID) error {
			session, err := sessions.GetSession(ctx, sessionID)
			if err != nil {
				return err
			}
			if session.UserID != target {
				return models.ErrForbidden
			}
			return nil
		},
	}).Routes()

	signup := postJSON(t, handler, "/api/v1/auth/signup", "{\"email\":\"user@example.test\",\"password\":\"Old12345\xff\",\"display_name\":\"Андрей\"}")
	if signup.Code != http.StatusCreated {
		t.Fatalf("регистрация: %d %s", signup.Code, signup.Body.String())
	}
	var user userResponse
	if err := json.Unmarshal(signup.Body.Bytes(), &user); err != nil {
		t.Fatal(err)
	}

	body := "{\"current_password\":\"Old12345\xff\",\"new_password\":\"Passw0rd\xff\xfe\"}"
	req := httptest.NewRequest(http.MethodPut, "/api/v1/users/"+user.ID+"/password", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(sessionCookie(t, signup))
	changed := httptest.NewRecorder()
	handler.ServeHTTP(changed, req)
	if changed.Code != http.StatusNoContent {
		t.Fatalf("смена пароля: %d %s", changed.Code, changed.Body.String())
	}

	for _, loginBody := range []string{
		"{\"email\":\"user@example.test\",\"password\":\"Passw0rd\xff\xfe\"}",
		`{"email":"user@example.test","password":"Passw0rd\ufffd\ufffd"}`,
	} {
		login := postJSON(t, handler, "/api/v1/auth/login", loginBody)
		if login.Code != http.StatusOK {
			t.Fatalf("вход с новым паролем: %d %s", login.Code, login.Body.String())
		}
	}
}

func TestLoginRejectsPasswordBeyondBcryptLimit(t *testing.T) {
	handler := newAuthHandler()
	password := "A1" + strings.Repeat("x", auth.MaxPasswordBytes-2)
	signup := postJSON(t, handler, "/api/v1/auth/signup", `{"email":"limit@example.test","display_name":"Лимит","password":"`+password+`"}`)
	if signup.Code != http.StatusCreated {
		t.Fatalf("регистрация с 72 байтами: %d %s", signup.Code, signup.Body.String())
	}
	login := postJSON(t, handler, "/api/v1/auth/login", `{"email":"limit@example.test","password":"`+password+`X"}`)
	if login.Code != http.StatusUnauthorized {
		t.Fatalf("пароль с лишним байтом: %d, ожидался 401", login.Code)
	}
}

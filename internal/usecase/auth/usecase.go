package auth

import (
	"context"
	"errors"
	"fmt"

	"2026_2_Na_Vse_200/pkg/events"

	"2026_2_Na_Vse_200/internal/usecase/ports"
	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/validation"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrUnauthorized       = errors.New("unauthorized")
)

type ValidationError struct{ Fields map[string]string }

func (e *ValidationError) Error() string { return "validation failed" }

type SignupInput struct {
	Email       string
	Password    string
	DisplayName string
}

type LoginInput struct {
	Email    string
	Password string
}

type Result struct {
	User    models.User
	Session models.Session
}

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -destination=mocks/mock_sessions.go -package=mocks . Sessions

// Sessions управляет сессиями для HTTP-сценариев входа и выхода.
type Sessions interface {
	CreateSession(ctx context.Context, userID models.UserID, credentialVersion int64) (models.Session, error)
	GetSession(context.Context, models.SessionID) (models.Session, error)
	DeleteSession(context.Context, models.SessionID) error
}

// Usecase выполняет сценарии авторизации через переданные зависимости.
type Usecase struct {
	events   events.EventSink
	users    ports.UserRepository
	sessions Sessions
	hasher   ports.PasswordHasher
}

func NewAuthUsecase(
	users ports.UserRepository,
	sessions Sessions,
	hasher ports.PasswordHasher,
) *Usecase {
	return &Usecase{users: users, sessions: sessions, hasher: hasher}
}

func (u *Usecase) signIn(ctx context.Context, user models.User) (Result, error) {

	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "auth.sign_in"})
	session, err := u.sessions.CreateSession(ctx, user.ID, user.CredentialVersion)
	if errors.Is(err, ErrInvalidCredentials) {
		u.events.Record(ctx, "auth.signIn: учётные данные изменились", nil, map[string]any{"user_id": string(user.ID)})
		return Result{}, ErrInvalidCredentials
	}
	if err != nil {
		u.events.Record(ctx, "auth.signIn: создание сессии", err, map[string]any{"user_id": string(user.ID)})
		return Result{}, fmt.Errorf("create session: %w", err)
	}
	u.events.Record(ctx, "auth.signIn: сессия создана", nil, map[string]any{"user_id": string(user.ID)})
	return Result{User: user, Session: session}, nil
}

func (u *Usecase) Signup(ctx context.Context, in SignupInput) (Result, error) {

	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "auth.signup"})

	form := validation.Signup(validation.SignupInput(in))
	if !form.Valid() {
		u.events.Record(ctx, "auth.Signup: ошибка валидации", nil, nil)
		return Result{}, &ValidationError{Fields: form.Fields}
	}
	hash, err := u.hasher.Hash(form.Password)
	if err != nil {
		u.events.Record(ctx, "auth.Signup: хеш пароля", err, nil)
		return Result{}, fmt.Errorf("hash password: %w", err)
	}
	user, err := u.users.Create(ctx, models.User{Email: form.Email, DisplayName: form.DisplayName, PasswordHash: hash})
	if err != nil {
		u.events.Record(ctx, "auth.Signup: создание пользователя", err, nil)
		return Result{}, fmt.Errorf("create user: %w", err)
	}
	u.events.Record(ctx, "auth.Signup: пользователь создан", nil, map[string]any{"user_id": string(user.ID)})
	return u.signIn(ctx, user)
}

func (u *Usecase) Login(ctx context.Context, in LoginInput) (Result, error) {

	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "auth.login"})

	form := validation.Login(validation.LoginInput(in))
	if !form.Valid() {
		u.events.Record(ctx, "auth.Login: ошибка валидации", nil, nil)
		return Result{}, &ValidationError{Fields: form.Fields}
	}
	user, err := u.users.GetByEmail(ctx, form.Email)
	if errors.Is(err, models.ErrUserNotFound) {
		u.events.Record(ctx, "auth.Login: пользователь не найден", nil, nil)
		return Result{}, ErrInvalidCredentials
	}
	if err != nil {
		u.events.Record(ctx, "auth.Login: чтение пользователя", err, nil)
		return Result{}, fmt.Errorf("find user: %w", err)
	}
	u.events.Record(ctx, "auth.Login: пользователь найден", nil, map[string]any{"user_id": string(user.ID)})

	matched, err := u.hasher.Verify(form.Password, user.PasswordHash)
	if err != nil {
		u.events.Record(ctx, "auth.Login: проверка пароля", err, map[string]any{"user_id": string(user.ID)})
		return Result{}, fmt.Errorf("verify password: %w", err)
	}
	if !matched {
		u.events.Record(ctx, "auth.Login: неверный пароль", nil, map[string]any{"user_id": string(user.ID)})
		return Result{}, ErrInvalidCredentials
	}
	return u.signIn(ctx, user)
}

func (u *Usecase) SessionByID(ctx context.Context, id models.SessionID) (models.Session, error) {

	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "auth.session_by_id"})
	session, err := u.sessions.GetSession(ctx, id)
	if errors.Is(err, models.ErrSessionNotFound) || errors.Is(err, models.ErrSessionExpired) {
		u.events.Record(ctx, "auth.SessionByID: сессия недоступна", nil, nil)
		return models.Session{}, err
	}
	if err != nil {
		u.events.Record(ctx, "auth.SessionByID: чтение сессии", err, nil)
		return models.Session{}, fmt.Errorf("read session: %w", err)
	}
	return session, nil
}

func (u *Usecase) Me(ctx context.Context, id models.SessionID) (models.User, error) {

	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "auth.me"})

	session, err := u.SessionByID(ctx, id)
	if errors.Is(err, models.ErrSessionNotFound) || errors.Is(err, models.ErrSessionExpired) {
		return models.User{}, ErrUnauthorized
	}
	if err != nil {
		return models.User{}, err
	}
	user, err := u.users.GetByID(ctx, session.UserID)
	if errors.Is(err, models.ErrUserNotFound) {
		u.events.Record(ctx, "auth.Me: пользователь не найден", nil, map[string]any{"user_id": string(session.UserID)})
		return models.User{}, ErrUnauthorized
	}
	if err != nil {
		u.events.Record(ctx, "auth.Me: чтение пользователя", err, map[string]any{"user_id": string(session.UserID)})
		return models.User{}, fmt.Errorf("find user: %w", err)
	}
	u.events.Record(ctx, "auth.Me: успех", nil, map[string]any{"user_id": string(user.ID)})
	return user, nil
}

func (u *Usecase) Logout(ctx context.Context, id models.SessionID) error {

	u.events.Record(ctx, "начало сценария", nil, map[string]any{"layer": "usecase", "operation": "auth.logout"})
	if id == "" {
		return nil
	}
	if err := u.sessions.DeleteSession(ctx, id); err != nil {
		u.events.Record(ctx, "auth.Logout: удаление сессии", err, nil)
		return fmt.Errorf("delete session: %w", err)
	}
	u.events.Record(ctx, "auth.Logout: сессия удалена", nil, nil)
	return nil
}

// WithEvents binds diagnostics at the composition root.
func (u *Usecase) WithEvents(sink events.EventSink) *Usecase {
	u.events = sink
	return u
}

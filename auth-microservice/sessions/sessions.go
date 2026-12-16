package sessions

import (
	"context"
	"time"
)

type SessionManager struct {
	repo  Repository
	newID func() SessionID
	now   func() time.Time
	ttl   time.Duration
}

func NewSessionManager(
	repo Repository,
	newID func() SessionID,
	now func() time.Time,
	ttl time.Duration,
) *SessionManager {
	return &SessionManager{repo: repo, newID: newID, now: now, ttl: ttl}
}

func (s *SessionManager) CreateSession(ctx context.Context, userID UserID, credentialVersion int64) (Session, error) {
	session := Session{
		ID: s.newID(), UserID: userID, ExpiresAt: s.now().Add(s.ttl),
		CredentialVersion: credentialVersion,
	}
	if err := s.repo.Create(ctx, session); err != nil {
		return Session{}, err
	}

	return session, nil
}

func (s *SessionManager) GetSession(ctx context.Context, id SessionID) (Session, error) {
	if id == "" {
		return Session{}, ErrSessionNotFound
	}
	session, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return Session{}, err
	}
	if session.IsExpired(s.now()) {
		return Session{}, ErrSessionExpired
	}
	return session, nil
}

func (s *SessionManager) DeleteSession(ctx context.Context, id SessionID) error {
	if id == "" {
		return nil
	}
	return s.repo.Delete(ctx, id)
}

func (s *SessionManager) CheckProfileAccess(ctx context.Context, id SessionID, target UserID) error {
	session, err := s.GetSession(ctx, id)
	if err == nil && session.UserID != target {
		err = ErrForbidden
	}

	return err
}

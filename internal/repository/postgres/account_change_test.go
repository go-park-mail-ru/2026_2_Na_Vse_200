package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"2026_2_Na_Vse_200/internal/models"
)

const lockHashQuery = "SELECT password_hash FROM account WHERE id=\\$1::uuid FOR UPDATE"

func expectLockedHash(mock sqlmock.Sqlmock, id, hash string) {
	mock.ExpectBegin()
	mock.ExpectQuery(lockHashQuery).WithArgs(id).
		WillReturnRows(sqlmock.NewRows([]string{"password_hash"}).AddRow(hash))
}

// TestChangeEmail проверяет транзакционную смену email с проверкой текущего хеша.
func TestChangeEmail(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		pool, mock := newMockPool(t)
		id := "11111111-1111-4111-8111-111111111111"
		expectLockedHash(mock, id, "hash-ok")
		created := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
		mock.ExpectQuery("UPDATE account SET email").WithArgs(id, "new@example.com").
			WillReturnRows(sqlmock.NewRows(userCols).
				AddRow(id, "new@example.com", "hash-ok", "Андрей", nil, created, 2))
		mock.ExpectCommit()

		repo := &UserRepo{pool: pool, transactions: pool}
		user, err := repo.ChangeEmail(context.Background(), models.UserID(id), "hash-ok", "new@example.com")
		if err != nil {
			t.Fatalf("ChangeEmail: %v", err)
		}
		if user.Email != "new@example.com" || user.CredentialVersion != 2 {
			t.Errorf("пользователь: %+v", user)
		}
	})

	t.Run("wrong current hash", func(t *testing.T) {
		pool, mock := newMockPool(t)
		id := "22222222-2222-4222-8222-222222222222"
		expectLockedHash(mock, id, "actual-hash")
		mock.ExpectRollback()

		repo := &UserRepo{pool: pool, transactions: pool}
		if _, err := repo.ChangeEmail(context.Background(), models.UserID(id), "other-hash", "new@example.com"); !errors.Is(err, models.ErrCurrentPassword) {
			t.Errorf("ожидалась ErrCurrentPassword, получено %v", err)
		}
	})

	t.Run("account not found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		id := "33333333-3333-4333-8333-333333333333"
		mock.ExpectBegin()
		mock.ExpectQuery(lockHashQuery).WithArgs(id).
			WillReturnRows(sqlmock.NewRows([]string{"password_hash"}))
		mock.ExpectRollback()

		repo := &UserRepo{pool: pool, transactions: pool}
		if _, err := repo.ChangeEmail(context.Background(), models.UserID(id), "hash", "new@example.com"); !errors.Is(err, models.ErrUnauthorized) {
			t.Errorf("ожидалась ErrUnauthorized, получено %v", err)
		}
	})
}

// TestChangePassword проверяет обновление хеша с инкрементом credential_version.
func TestChangePassword(t *testing.T) {
	pool, mock := newMockPool(t)
	id := "44444444-4444-4444-8444-444444444444"
	expectLockedHash(mock, id, "hash-ok")
	mock.ExpectExec("UPDATE account").WithArgs(id, "next-hash").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	repo := &UserRepo{pool: pool, transactions: pool}
	if err := repo.ChangePassword(context.Background(), models.UserID(id), "hash-ok", "next-hash"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
}

// TestDeleteAccount проверяет перенос треков служебному аккаунту и удаление.
func TestDeleteAccount(t *testing.T) {
	owner := "55555555-5555-4555-8555-555555555555"

	t.Run("success", func(t *testing.T) {
		pool, mock := newMockPool(t)
		expectLockedHash(mock, owner, "hash-ok")
		mock.ExpectQuery("SELECT id::text FROM account WHERE system_key").WithArgs("catalog_owner").
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("catalog-id"))
		mock.ExpectExec("UPDATE track SET uploader_id").WithArgs(owner, "catalog-id").
			WillReturnResult(sqlmock.NewResult(0, 3))
		mock.ExpectExec("DELETE FROM listening_event").WithArgs(owner).
			WillReturnResult(sqlmock.NewResult(0, 2))
		mock.ExpectExec("DELETE FROM account WHERE id").WithArgs(owner).
			WillReturnResult(sqlmock.NewResult(0, 1))
		mock.ExpectCommit()

		repo := &UserRepo{pool: pool, transactions: pool}
		if err := repo.DeleteAccount(context.Background(), models.UserID(owner), "hash-ok"); err != nil {
			t.Fatalf("DeleteAccount: %v", err)
		}
	})

	t.Run("catalog owner forbidden", func(t *testing.T) {
		pool, mock := newMockPool(t)
		expectLockedHash(mock, owner, "hash-ok")
		mock.ExpectQuery("SELECT id::text FROM account WHERE system_key").WithArgs("catalog_owner").
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(owner))
		mock.ExpectRollback()

		repo := &UserRepo{pool: pool, transactions: pool}
		if err := repo.DeleteAccount(context.Background(), models.UserID(owner), "hash-ok"); !errors.Is(err, models.ErrForbidden) {
			t.Errorf("ожидалась ErrForbidden, получено %v", err)
		}
	})
}

// TestUserGetByID проверяет чтение аккаунта по ID.
func TestUserGetByID(t *testing.T) {
	t.Run("found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		id := "66666666-6666-4666-8666-666666666666"
		created := time.Date(2026, 1, 10, 8, 0, 0, 0, time.UTC)
		mock.ExpectQuery(`WHERE id = \$1::uuid`).WithArgs(id).
			WillReturnRows(sqlmock.NewRows(userCols).
				AddRow(id, "a@example.com", "hash", "Андрей", nil, created, 1))

		repo := &UserRepo{pool: pool, transactions: pool}
		user, err := repo.GetByID(context.Background(), models.UserID(id))
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if user.Email != "a@example.com" {
			t.Errorf("пользователь: %+v", user)
		}
	})

	t.Run("not found", func(t *testing.T) {
		pool, mock := newMockPool(t)
		id := "77777777-7777-4777-8777-777777777777"
		mock.ExpectQuery(`WHERE id = \$1::uuid`).WithArgs(id).
			WillReturnRows(sqlmock.NewRows(userCols))

		repo := &UserRepo{pool: pool, transactions: pool}
		if _, err := repo.GetByID(context.Background(), models.UserID(id)); !errors.Is(err, models.ErrUserNotFound) {
			t.Errorf("ожидалась ErrUserNotFound, получено %v", err)
		}
	})
}

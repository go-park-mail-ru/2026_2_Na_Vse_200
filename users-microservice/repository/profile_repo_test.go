package postgres

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5"

	"2026_2_Na_Vse_200/pkg/models"
)

const updateUser = `
	UPDATE account SET display_name = $3
	WHERE id = $1::uuid AND email = $2
	RETURNING id::text, email, display_name, avatar_file_id::text, created_at`

const setAvatarQuery = `
	UPDATE account SET avatar_file_id = $2::uuid
	WHERE id = $1::uuid
	RETURNING id::text, email, display_name, avatar_file_id::text, created_at`

var profileCols = []string{"id", "email", "display_name", "avatar_file_id", "created_at"}

type sqlDB struct {
	db *sql.DB
}

// QueryRow передаёт запрос репозитория в sqlmock через database/sql.
func (d sqlDB) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	return sqlRow{row: d.db.QueryRowContext(ctx, query, args...)}
}

// Begin позволяет существующим sqlmock-тестам проверять транзакции pgx.
func (d sqlDB) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return sqlTransaction{tx: tx}, nil
}

type sqlTransaction struct {
	pgx.Tx
	tx *sql.Tx
}

func (t sqlTransaction) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	return sqlRow{row: t.tx.QueryRowContext(ctx, query, args...)}
}

func (t sqlTransaction) Commit(context.Context) error { return t.tx.Commit() }
func (t sqlTransaction) Rollback(context.Context) error {
	err := t.tx.Rollback()
	if errors.Is(err, sql.ErrTxDone) {
		return pgx.ErrTxClosed
	}
	return err
}

type sqlRow struct {
	row *sql.Row
}

// Scan возвращает ошибку отсутствия строки в том же виде, что и pgx.
func (r sqlRow) Scan(dst ...any) error {
	err := r.row.Scan(dst...)
	if errors.Is(err, sql.ErrNoRows) {
		return pgx.ErrNoRows
	}
	return err
}

// newUserMock создаёт репозиторий с sqlmock и проверяет ожидания после теста.
func newUserMock(t *testing.T) (*UserRepo, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatalf("создание sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = db.Close()
	})
	return &UserRepo{pool: sqlDB{db: db}, transactions: sqlDB{db: db}}, mock
}

// TestUserUpdateProfile проверяет изменение профиля с сохранением аватара.
func TestUserUpdateProfile(t *testing.T) {
	repo, mock := newUserMock(t)
	avatar := models.MediaFileID("22222222-2222-4222-8222-222222222222")
	want := models.User{
		ID:           "11111111-1111-4111-8111-111111111111",
		Email:        "andrey@example.com",
		DisplayName:  "Андрей",
		AvatarFileID: &avatar,
		CreatedAt:    time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC),
	}
	mock.ExpectBegin()
	mock.ExpectQuery(updateUser).
		WithArgs(string(want.ID), want.Email, want.DisplayName).
		WillReturnRows(sqlmock.NewRows(profileCols).AddRow(string(want.ID), want.Email,
			want.DisplayName, string(avatar), want.CreatedAt))

	mock.ExpectCommit()
	got, err := repo.UpdateProfile(context.Background(), want.ID, want.Email, want.DisplayName)
	if err != nil {
		t.Fatalf("UpdateProfile: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("профиль = %+v, ожидался %+v", got, want)
	}
}

// TestUserSetAvatar проверяет привязку файла к пользователю.
func TestUserSetAvatar(t *testing.T) {
	repo, mock := newUserMock(t)
	avatar := models.MediaFileID("22222222-2222-4222-8222-222222222222")
	want := models.User{
		ID:           "11111111-1111-4111-8111-111111111111",
		Email:        "andrey@example.com",
		DisplayName:  "Андрей",
		AvatarFileID: &avatar,
		CreatedAt:    time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC),
	}
	mock.ExpectBegin()
	mock.ExpectQuery(setAvatarQuery).
		WithArgs(string(want.ID), string(avatar)).
		WillReturnRows(sqlmock.NewRows(profileCols).AddRow(string(want.ID), want.Email,
			want.DisplayName, string(avatar), want.CreatedAt))

	mock.ExpectCommit()
	got, err := repo.SetAvatar(context.Background(), want.ID, avatar)
	if err != nil {
		t.Fatalf("SetAvatar: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("профиль = %+v, ожидался %+v", got, want)
	}
}

package postgres

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgxpool"

	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/pkg/postgres"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const profileColumns = `id::text, email, display_name, avatar_file_id::text, created_at`

func (r *UserRepo) GetProfile(ctx context.Context, id models.UserID) (models.User, error) {
	ctx = postgres.WithDBOperation(ctx, "profile.get")
	const query = `SELECT ` + profileColumns + ` FROM account WHERE id = $1::uuid`
	return scanProfile(r.pool.QueryRow(ctx, query, string(id)))
}

func scanProfile(row pgx.Row) (models.User, error) {
	var user models.User
	err := row.Scan(&user.ID, &user.Email, &user.DisplayName, &user.AvatarFileID, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) || isInvalidID(err) {
		return models.User{}, models.ErrUserNotFound
	}
	return user, err
}

func (r *UserRepo) UpdateProfile(ctx context.Context, id models.UserID, email, displayName string) (models.User, error) {
	ctx = postgres.WithDBOperation(ctx, "profile.update")
	const query = `
 UPDATE account SET display_name = $3
 WHERE id = $1::uuid AND email = $2
 RETURNING ` + profileColumns
	var user models.User
	err := pgx.BeginFunc(ctx, r.transactions, func(tx pgx.Tx) error {
		var err error
		user, err = scanProfile(tx.QueryRow(ctx, query, string(id), email, displayName))
		return err
	})
	if isEmailConflict(err) {
		return models.User{}, models.ErrEmailTaken
	}
	if errors.Is(err, models.ErrUserNotFound) {
		return models.User{}, models.ErrUserNotFound
	}
	if err != nil {
		return models.User{}, fmt.Errorf("update profile: %w", err)
	}
	return user, nil
}

// SetAvatar привязывает уже сохранённый файл к пользователю.
func (r *UserRepo) SetAvatar(ctx context.Context, id models.UserID, fileID models.MediaFileID) (models.User, error) {
	ctx = postgres.WithDBOperation(ctx, "profile.set_avatar")
	var user models.User
	err := pgx.BeginFunc(ctx, r.transactions, func(tx pgx.Tx) error {
		var err error
		user, err = setAvatar(ctx, tx, id, fileID)
		return err
	})
	if err != nil {
		return models.User{}, fmt.Errorf("set avatar: %w", err)
	}
	return user, nil
}

// SaveAvatar создаёт метаданные и привязывает аватар в одной транзакции.
func (r *UserRepo) SaveAvatar(ctx context.Context, id models.UserID, file models.MediaFile) (models.User, error) {
	ctx = postgres.WithDBOperation(ctx, "profile.save_avatar")
	var user models.User
	err := pgx.BeginFunc(ctx, r.transactions, func(tx pgx.Tx) error {
		saved, err := createMedia(ctx, tx, file)
		if err != nil {
			return err
		}
		user, err = setAvatar(ctx, tx, id, saved.ID)
		return err
	})
	if err != nil {
		return models.User{}, fmt.Errorf("save avatar: %w", err)
	}
	return user, nil
}

func setAvatar(ctx context.Context, db rowQuerier, id models.UserID, fileID models.MediaFileID) (models.User, error) {
	const query = `
 UPDATE account SET avatar_file_id = $2::uuid
 WHERE id = $1::uuid
 RETURNING ` + profileColumns
	return scanProfile(db.QueryRow(ctx, query, string(id), string(fileID)))
}

func isInvalidID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

type rowQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

type UserRepo struct {
	pool         rowQuerier
	transactions interface {
		Begin(context.Context) (pgx.Tx, error)
	}
}

func NewUserRepo(pool *pgxpool.Pool) *UserRepo {
	return &UserRepo{pool: pool, transactions: pool}
}

func isEmailConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "account_email_uk"
}

func createMedia(ctx context.Context, db rowQuerier, file models.MediaFile) (models.MediaFile, error) {
	const query = `
 INSERT INTO media_file (storage_key, mime_type, byte_size, duration_ms)
 VALUES ($1, $2, $3, $4)
 RETURNING id::text, created_at, updated_at`
	err := db.QueryRow(ctx, query, file.StorageKey, file.MIMEType, file.ByteSize, file.DurationMS).
		Scan(&file.ID, &file.CreatedAt, &file.UpdatedAt)
	if err != nil {
		return models.MediaFile{}, fmt.Errorf("create media file: %w", err)
	}
	return file, nil
}

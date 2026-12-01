package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// dbPool описывает минимальные возможности соединения, которыми пользуются
// репозитории. *pgxpool.Pool удовлетворяет интерфейсу, а в тестах его можно
// подменить sqlmock-адаптером.
type dbPool interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Begin(context.Context) (pgx.Tx, error)
	BeginTx(context.Context, pgx.TxOptions) (pgx.Tx, error)
}

var _ dbPool = (*pgxpool.Pool)(nil)

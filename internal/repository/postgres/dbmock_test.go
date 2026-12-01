package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// sliceValueConverter превращает []string в строку: sqlmock работает через
// database/sql, где срезы строк не являются допустимым типом аргумента.
type sliceValueConverter struct{}

func (sliceValueConverter) ConvertValue(v any) (driver.Value, error) {
	if slice, ok := v.([]string); ok {
		return strings.Join(slice, ","), nil
	}
	return driver.DefaultParameterConverter.ConvertValue(v)
}

// mockPool реализует dbPool поверх sqlmock для тестов репозиториев.
type mockPool struct {
	db *sql.DB
}

func (p mockPool) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	rows, err := p.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return sqlRows{rows: rows}, nil
}

func (p mockPool) QueryRow(ctx context.Context, query string, args ...any) pgx.Row {
	return sqlRow{row: p.db.QueryRowContext(ctx, query, args...)}
}

func (p mockPool) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	res, err := p.db.ExecContext(ctx, query, args...)
	return resultTag(res), err
}

func (p mockPool) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return sqlTransaction{tx: tx}, nil
}

func (p mockPool) BeginTx(ctx context.Context, _ pgx.TxOptions) (pgx.Tx, error) {
	return p.Begin(ctx)
}

// stringSliceScanner позволяет сканировать текстовое представление массива
// в *[]string: pgx делает это нативно, а database/sql — нет.
type stringSliceScanner struct{ target *[]string }

func (s stringSliceScanner) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*s.target = nil
		return nil
	case string:
		if v == "" {
			*s.target = []string{}
			return nil
		}
		*s.target = strings.Split(v, ",")
		return nil
	default:
		return fmt.Errorf("scan []string из %T не поддержан", src)
	}
}

// wrapDst заменяет *[]string в аргументах Scan на сканер-обёртку.
func wrapDst(dst []any) []any {
	out := make([]any, len(dst))
	for i, d := range dst {
		if p, ok := d.(*[]string); ok {
			out[i] = stringSliceScanner{target: p}
		} else {
			out[i] = d
		}
	}
	return out
}

// Query позволяет мокать многострочные выборки внутри транзакций pgx.
func (t sqlTransaction) Query(ctx context.Context, query string, args ...any) (pgx.Rows, error) {
	rows, err := t.tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return sqlRows{rows: rows}, nil
}

// Exec возвращает sql.Result в виде pgconn.CommandTag с числом затронутых строк.
func (t sqlTransaction) Exec(ctx context.Context, query string, args ...any) (pgconn.CommandTag, error) {
	res, err := t.tx.ExecContext(ctx, query, args...)
	return resultTag(res), err
}

// resultTag переводит RowsAffected из database/sql в формат command tag PostgreSQL.
func resultTag(res sql.Result) pgconn.CommandTag {
	if res == nil {
		return pgconn.CommandTag{}
	}
	affected, err := res.RowsAffected()
	if err != nil {
		affected = 0
	}
	return pgconn.NewCommandTag("UPDATE " + strconv.FormatInt(affected, 10))
}

// sqlRows адаптирует *sql.Rows под pgx.Rows; неиспользуемые методы
// достаются из встроенного nil-интерфейса и в тестах не вызываются.
type sqlRows struct {
	pgx.Rows
	rows *sql.Rows
}

func (r sqlRows) Close()                   { _ = r.rows.Close() }
func (r sqlRows) Err() error               { return r.rows.Err() }
func (r sqlRows) Next() bool               { return r.rows.Next() }
func (r sqlRows) Scan(dst ...any) error    { return r.rows.Scan(wrapDst(dst)...) }

// newMockPool создаёт пул на sqlmock с regexp-сопоставлением запросов и
// проверяет ожидания после теста.
func newMockPool(t *testing.T) (mockPool, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.ValueConverterOption(sliceValueConverter{}))
	if err != nil {
		t.Fatalf("создание sqlmock: %v", err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = db.Close()
	})
	return mockPool{db: db}, mock
}

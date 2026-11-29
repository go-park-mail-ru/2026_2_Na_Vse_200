package migration

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMigrationTransaction(t *testing.T) {
	const query = "CREATE TABLE example (id integer)"

	t.Run("commit", func(t *testing.T) {
		driver, mock := newMockMigration(t)
		mock.ExpectBegin()
		mock.ExpectExec(query).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit()

		if err := runTestMigration(driver, query); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("begin failure", func(t *testing.T) {
		failure := errors.New("begin failed")
		driver, mock := newMockMigration(t)
		mock.ExpectBegin().WillReturnError(failure)

		if err := runTestMigration(driver, query); !errors.Is(err, failure) {
			t.Fatalf("begin error = %v, want %v", err, failure)
		}
	})

	t.Run("SQL failure rolls back", func(t *testing.T) {
		failure := errors.New("SQL failed")
		driver, mock := newMockMigration(t)
		mock.ExpectBegin()
		mock.ExpectExec(query).WillReturnError(failure)
		mock.ExpectRollback()

		if err := runTestMigration(driver, query); !errors.Is(err, failure) {
			t.Fatalf("execution error = %v, want %v", err, failure)
		}
	})

	t.Run("rollback failure is preserved", func(t *testing.T) {
		failure := errors.New("SQL failed")
		rollbackFailure := errors.New("rollback failed")
		driver, mock := newMockMigration(t)
		mock.ExpectBegin()
		mock.ExpectExec(query).WillReturnError(failure)
		mock.ExpectRollback().WillReturnError(rollbackFailure)

		err := runTestMigration(driver, query)
		if !errors.Is(err, failure) || !errors.Is(err, rollbackFailure) {
			t.Fatalf("error = %v, want both %v and %v", err, failure, rollbackFailure)
		}
	})

	t.Run("commit failure", func(t *testing.T) {
		failure := errors.New("commit failed")
		driver, mock := newMockMigration(t)
		mock.ExpectBegin()
		mock.ExpectExec(query).WillReturnResult(sqlmock.NewResult(0, 0))
		mock.ExpectCommit().WillReturnError(failure)

		if err := runTestMigration(driver, query); !errors.Is(err, failure) {
			t.Fatalf("commit error = %v, want %v", err, failure)
		}
	})
}

func newMockMigration(t *testing.T) (transactionDriver, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherEqual))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		mock.ExpectClose()
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return transactionDriver{db: db, ctx: t.Context()}, mock
}

func runTestMigration(driver transactionDriver, query string) error {
	return driver.Run(strings.NewReader("BEGIN;\n" + query + "\nCOMMIT;"))
}

func TestMigrationRejectsUnreadableOrIncompleteSQL(t *testing.T) {
	driver := transactionDriver{ctx: t.Context()}
	readErr := errors.New("unreadable source")
	if err := driver.Run(iotest.ErrReader(readErr)); !errors.Is(err, readErr) {
		t.Fatalf("read failure = %v, want %v", err, readErr)
	}
	if err := driver.Run(strings.NewReader("BEGIN; SELECT 1;")); err == nil ||
		!strings.Contains(err.Error(), "both BEGIN and COMMIT") {
		t.Fatalf("unexpected validation error: %v", err)
	}
}

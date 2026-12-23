package migration

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"2026_2_Na_Vse_200/db/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func migrationDatabase(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("set TEST_POSTGRES_DSN to run migrations in an isolated schema")
	}
	ctx := context.Background()
	admin, err := connectDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "migration_test_" + strings.ReplaceAll(uuid.New().String(), "-", "")
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := admin.ExecContext(ctx, "CREATE SCHEMA "+quoted); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.ExecContext(context.Background(), "DROP SCHEMA "+quoted+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = make(map[string]string)
	}
	cfg.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestEmbeddedMigrationsRoundTrip(t *testing.T) {
	db := migrationDatabase(t)
	ctx := context.Background()
	runner, err := newMigrator(ctx, db, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		a, b := runner.Close()
		if err := errors.Join(a, b); err != nil {
			t.Error(err)
		}
	})
	if err := applyMigrations(ctx, runner, command{action: "up"}); err != nil {
		t.Fatal(err)
	}
	version, dirty, err := runner.Version()
	if err != nil || version != 19 || dirty {
		t.Fatalf("version=%d dirty=%t error=%v", version, dirty, err)
	}
	var indexExists bool
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('playlist_owner_created_idx') IS NOT NULL").Scan(&indexExists); err != nil || !indexExists {
		t.Fatalf("playlist index exists=%t error=%v", indexExists, err)
	}
	if err := applyMigrations(ctx, runner, command{action: "up"}); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, runner, command{action: "down", steps: 12}); err != nil {
		t.Fatal(err)
	}
	version, dirty, err = runner.Version()
	if err != nil || version != 6 || dirty {
		t.Fatalf("version=%d dirty=%t error=%v", version, dirty, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT to_regclass('playlist_owner_created_idx') IS NOT NULL").Scan(&indexExists); err != nil || indexExists {
		t.Fatalf("playlist index exists after rollback=%t error=%v", indexExists, err)
	}
	if _, err := db.ExecContext(ctx, `
		WITH uploader AS (SELECT id FROM account LIMIT 1),
		audio AS (
			INSERT INTO media_file (storage_key, mime_type, byte_size, duration_ms)
			VALUES ('audio/migration.wav', 'audio/wav', 16, 1000) RETURNING id
		),
		t AS (
			INSERT INTO track (uploader_id, title, audio_file_id)
			SELECT uploader.id, 'Migration track', audio.id FROM uploader CROSS JOIN audio RETURNING id
		),
		p AS (
			INSERT INTO playlist (owner_id, title) SELECT id, 'Migration playlist' FROM uploader RETURNING id
		)
		INSERT INTO playlist_item (playlist_id, track_id, position)
		SELECT p.id, t.id, position FROM p CROSS JOIN t CROSS JOIN (VALUES (2), (5)) AS positions(position)
	`); err != nil {
		t.Fatal(err)
	}
	if err := applyMigrations(ctx, runner, command{action: "up"}); err != nil {
		t.Fatal(err)
	}
	var count, position int
	if err := db.QueryRowContext(ctx, "SELECT count(*), min(position) FROM playlist_item").Scan(&count, &position); err != nil {
		t.Fatal(err)
	}
	if count != 1 || position != 2 {
		t.Fatalf("expected one row at original position 2, got count=%d position=%d", count, position)
	}

}

func TestFailedMigrationRollsBack(t *testing.T) {
	db := migrationDatabase(t)
	files := fstest.MapFS{
		"000001_first.up.sql":  {Data: []byte("BEGIN; CREATE TABLE kept (id int); COMMIT;")},
		"000002_second.up.sql": {Data: []byte("BEGIN; CREATE TABLE rolled_back (id int); SELECT 1/0; COMMIT;")},
	}
	ctx := context.Background()
	runner, err := newMigrator(ctx, db, files)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	if err := applyMigrations(ctx, runner, command{action: "up"}); err == nil {
		t.Fatal("invalid SQL succeeded")
	}
	assertTable(t, db, "kept", true)
	assertTable(t, db, "rolled_back", false)
	version, dirty, err := runner.Version()
	if err != nil || version != 2 || !dirty {
		t.Fatalf("version=%d dirty=%t error=%v", version, dirty, err)
	}
}

func TestCancelledMigrationRollsBack(t *testing.T) {
	db := migrationDatabase(t)
	files := fstest.MapFS{
		"000001_slow.up.sql": {Data: []byte("BEGIN; CREATE TABLE cancelled (id int); SELECT pg_sleep(10); COMMIT;")},
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	runner, err := newMigrator(ctx, db, files)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	if err := applyMigrations(ctx, runner, command{action: "up"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	assertTable(t, db, "cancelled", false)
	version, dirty, err := runner.Version()
	if err != nil || version != 1 || !dirty {
		t.Fatalf("version=%d dirty=%t error=%v", version, dirty, err)
	}
}

func assertTable(t *testing.T, db *sql.DB, name string, want bool) {
	t.Helper()
	var table sql.NullString
	if err := db.QueryRowContext(context.Background(), "SELECT to_regclass($1)::text", name).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if table.Valid != want {
		t.Fatalf("table %s exists=%t, want %t", name, table.Valid, want)
	}
}

func TestUpgradeRoomSchemaWithoutPlaylistShare(t *testing.T) {
	db := migrationDatabase(t)
	runner, err := newMigrator(t.Context(), db, migrations.Files)
	if err != nil {
		t.Fatal(err)
	}
	defer runner.Close()
	if err := runner.Migrate(16); err != nil {
		t.Fatal(err)
	}
	// Reproduce dev's version 16 in this isolated test schema.
	if _, err := db.ExecContext(t.Context(), "DROP TABLE playlist_share"); err != nil {
		t.Fatal(err)
	}
	if err := runner.Up(); err != nil {
		t.Fatal(err)
	}
	var original, after int64
	const relation = "SELECT 'playlist_share'::regclass::oid::bigint"
	if err := db.QueryRowContext(t.Context(), relation).Scan(&original); err != nil {
		t.Fatal(err)
	}
	if err := runner.Steps(-1); err != nil {
		t.Fatal(err)
	}
	if err := runner.Up(); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), relation).Scan(&after); err != nil || after != original {
		t.Fatalf("playlist_share replaced after rollback and upgrade: %d -> %d, err=%v", original, after, err)
	}
}

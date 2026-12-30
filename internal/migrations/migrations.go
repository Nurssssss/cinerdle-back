// Package migrations создаёт и обновляет схему базы.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"

	"github.com/lib/pq"
)

//go:embed *.sql
var files embed.FS

// Произвольное число: не даёт двум процессам мигрировать одну базу сразу.
const lockID = 7215340912

var ownTables = []string{
	"users", "email_verifications", "registrations", "movies", "persons",
	"movie_person_roles", "start_movies", "game_sessions", "game_moves",
	"revoked_sessions", "password_resets",
}

// Run применяет недостающие миграции, каждую в своей транзакции.
func Run(ctx context.Context, db *sql.DB) error { return run(ctx, db, files) }

func run(ctx context.Context, db *sql.DB, files fs.FS) (err error) {
	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("подключение к базе: %w", err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", int64(lockID)); err != nil {
		return fmt.Errorf("блокировка миграций: %w", err)
	}
	defer func() {
		if _, unlockErr := conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", int64(lockID)); unlockErr != nil && err == nil {
			err = fmt.Errorf("снятие блокировки миграций: %w", unlockErr)
		}
	}()

	if err := prepare(ctx, conn); err != nil {
		return err
	}
	names, err := fs.Glob(files, "*.sql") // отсортированы по имени
	if err != nil {
		return err
	}
	for _, name := range names {
		version := strings.TrimSuffix(name, ".sql")
		var applied bool
		if err := conn.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)", version).Scan(&applied); err != nil {
			return fmt.Errorf("чтение schema_migrations: %w", err)
		}
		if applied {
			continue
		}
		if err := apply(ctx, conn, files, name, version); err != nil {
			return fmt.Errorf("миграция %s: %w", version, err)
		}
		slog.Info("миграция применена", "version", version)
	}
	return nil
}

func prepare(ctx context.Context, conn *sql.Conn) error {
	var exists bool
	err := conn.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = 'schema_migrations')`).Scan(&exists)
	if err != nil {
		return fmt.Errorf("проверка schema_migrations: %w", err)
	}
	if exists {
		return nil
	}
	var old []string
	err = conn.QueryRowContext(ctx, `SELECT COALESCE(array_agg(table_name::text ORDER BY table_name), '{}')
		FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = ANY($1)`, pq.Array(ownTables)).Scan(pq.Array(&old))
	if err != nil {
		return fmt.Errorf("поиск старых таблиц: %w", err)
	}
	if len(old) > 0 {
		return fmt.Errorf("в базе уже есть таблицы (%s), созданные не миграциями: ничего не изменено; "+
			"создайте новую пустую базу и укажите её в DATABASE_URL", strings.Join(old, ", "))
	}
	_, err = conn.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version TEXT PRIMARY KEY, applied_at TIMESTAMPTZ NOT NULL DEFAULT now())`)
	if err != nil {
		return fmt.Errorf("создание schema_migrations: %w", err)
	}
	return nil
}

func apply(ctx context.Context, conn *sql.Conn, files fs.FS, name, version string) error {
	script, err := fs.ReadFile(files, name)
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, string(script)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
		return err
	}
	return tx.Commit()
}

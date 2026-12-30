package repository

import (
	"context"
	"database/sql"
	"time"

	"github.com/gofrs/uuid"
)

type PostgresRevokedSessionRepository struct {
	db *sql.DB
}

func NewPostgresRevokedSessionRepository(db *sql.DB) *PostgresRevokedSessionRepository {
	return &PostgresRevokedSessionRepository{db: db}
}

// Revoke запоминает отозванную сессию до expiresAt и забывает уже ненужные.
func (r *PostgresRevokedSessionRepository) Revoke(ctx context.Context, sessionID uuid.UUID, now, expiresAt time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO revoked_sessions (session_id, expires_at) VALUES ($1, $2) ON CONFLICT DO NOTHING", sessionID, expiresAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM revoked_sessions WHERE expires_at < $1", now); err != nil {
		return err
	}
	return tx.Commit()
}

// IsActive сообщает, что сессию не завершили ни выходом, ни сменой пароля.
func (r *PostgresRevokedSessionRepository) IsActive(ctx context.Context, userID, sessionID uuid.UUID, version int) (bool, error) {
	var active bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id = $1 AND session_version = $2)
		AND NOT EXISTS (SELECT 1 FROM revoked_sessions WHERE session_id = $3)`, userID, version, sessionID).Scan(&active)
	return active, err
}

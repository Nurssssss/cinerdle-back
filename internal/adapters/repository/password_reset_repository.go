package repository

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/gofrs/uuid"
)

type PostgresPasswordResetRepository struct {
	db *sql.DB
}

func NewPostgresPasswordResetRepository(db *sql.DB) *PostgresPasswordResetRepository {
	return &PostgresPasswordResetRepository{db: db}
}

// Save запоминает ссылку, отменяя прежнюю ссылку этого пользователя. Если два
// письма уходили одновременно, остаётся та, что выпущена позже.
func (r *PostgresPasswordResetRepository) Save(ctx context.Context, userID uuid.UUID, tokenHash []byte, expires time.Time) error {
	if _, err := r.db.ExecContext(ctx, "DELETE FROM password_resets WHERE expires_at < now()"); err != nil {
		return err
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO password_resets (user_id, token_hash, expires_at) VALUES ($1, $2, $3)
		ON CONFLICT (user_id) DO UPDATE SET token_hash = EXCLUDED.token_hash, expires_at = EXCLUDED.expires_at
		WHERE password_resets.expires_at < EXCLUDED.expires_at`,
		userID, tokenHash, expires)
	return err
}

func (r *PostgresPasswordResetRepository) Exists(ctx context.Context, tokenHash []byte) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM password_resets WHERE token_hash = $1 AND expires_at > now())", tokenHash).Scan(&exists)
	return exists, err
}

// Use тратит ссылку, меняет пароль и завершает все входы пользователя, всё в
// одной транзакции. Ссылка не действует: ErrResetInvalid.
func (r *PostgresPasswordResetRepository) Use(ctx context.Context, tokenHash []byte, passwordHash string) (*domain.User, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var userID uuid.UUID
	err = tx.QueryRowContext(ctx, "DELETE FROM password_resets WHERE token_hash = $1 AND expires_at > now() RETURNING user_id", tokenHash).Scan(&userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrors.ErrResetInvalid
	}
	if err != nil {
		return nil, err
	}
	user, err := scanUser(tx.QueryRowContext(ctx, `UPDATE users
		SET password_hash = $2, session_version = session_version + 1, updated_at = now()
		WHERE id = $1 AND NOT is_guest RETURNING `+userColumns, userID, passwordHash))
	if err != nil {
		return nil, err
	}
	return user, tx.Commit()
}

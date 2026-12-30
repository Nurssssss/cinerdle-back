package repository

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"context"
	"database/sql"
	"errors"

	"github.com/gofrs/uuid"
	"github.com/lib/pq"
)

type PostgresUserRepository struct {
	db *sql.DB
}

func NewPostgresUserRepository(db *sql.DB) *PostgresUserRepository {
	return &PostgresUserRepository{db: db}
}

const userColumns = "id, COALESCE(email, ''), COALESCE(password_hash, ''), nickname, is_guest, session_version, wins, losses, rating, created_at, updated_at"

func scanUser(row *sql.Row) (*domain.User, error) {
	user := &domain.User{}
	err := row.Scan(&user.ID, &user.Email, &user.PasswordHash, &user.Nickname, &user.IsGuest, &user.SessionVersion,
		&user.Wins, &user.Losses, &user.Rating, &user.CreatedAt, &user.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	if err != nil {
		return nil, mapUnique(err)
	}
	return user, nil
}

// mapUnique превращает нарушение уникальности в ошибку контракта.
func mapUnique(err error) error {
	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		switch pqErr.Constraint {
		case "users_email_key":
			return apperrors.ErrEmailTaken
		case "users_account_nickname_key":
			return apperrors.ErrNicknameTaken
		}
	}
	return err
}

func (pst *PostgresUserRepository) CreateGuest(ctx context.Context, nickname string) (*domain.User, error) {
	return scanUser(pst.db.QueryRowContext(ctx,
		"INSERT INTO users (nickname, nickname_key, is_guest) VALUES ($1, $2, TRUE) RETURNING "+userColumns,
		nickname, domain.NicknameKey(nickname)))
}

func (pst *PostgresUserRepository) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	return scanUser(pst.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE email = $1", email))
}

func (pst *PostgresUserRepository) FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error) {
	return scanUser(pst.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM users WHERE id = $1", id))
}

func (pst *PostgresUserRepository) AccountNicknameExists(ctx context.Context, nickname string) (bool, error) {
	var exists bool
	err := pst.db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM users WHERE nickname_key = $1 AND NOT is_guest)",
		domain.NicknameKey(nickname)).Scan(&exists)
	return exists, err
}

func (pst *PostgresUserRepository) UpdateNickname(ctx context.Context, id uuid.UUID, nickname string) (*domain.User, error) {
	return scanUser(pst.db.QueryRowContext(ctx,
		"UPDATE users SET nickname = $2, nickname_key = $3, updated_at = now() WHERE id = $1 RETURNING "+userColumns,
		id, nickname, domain.NicknameKey(nickname)))
}

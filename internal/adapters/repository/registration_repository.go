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

type PostgresRegistrationRepository struct {
	db *sql.DB
}

func NewPostgresRegistrationRepository(db *sql.DB) *PostgresRegistrationRepository {
	return &PostgresRegistrationRepository{db: db}
}

// Create сохраняет заявку, убирая просроченные и ту, которую она заменяет.
func (r *PostgresRegistrationRepository) Create(ctx context.Context, reg *domain.Registration, replaces uuid.UUID) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Просроченные держим ещё сутки, чтобы отвечать «код просрочен», а не «неверный код».
	if _, err := tx.ExecContext(ctx, "DELETE FROM registrations WHERE id = $1 OR expires_at < now() - interval '1 day'", replaces); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO registrations (id, email, nickname, password_hash, code_hash, expires_at, guest_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		reg.ID, reg.Email, reg.Nickname, reg.PasswordHash, reg.CodeHash, reg.ExpiresAt, reg.GuestID)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *PostgresRegistrationRepository) Delete(ctx context.Context, id uuid.UUID) error {
	_, err := r.db.ExecContext(ctx, "DELETE FROM registrations WHERE id = $1", id)
	return err
}

// Find возвращает заявку или ErrNotFound.
func (r *PostgresRegistrationRepository) Find(ctx context.Context, id uuid.UUID, email string) (*domain.Registration, error) {
	return scanRegistration(r.db.QueryRowContext(ctx,
		"SELECT "+registrationColumns+" FROM registrations WHERE id = $1 AND email = $2", id, email))
}

// ReplaceCode меняет код заявки, обнуляя попытки. Прежний код перестаёт действовать.
func (r *PostgresRegistrationRepository) ReplaceCode(ctx context.Context, id uuid.UUID, codeHash []byte, expiresAt time.Time) error {
	_, err := r.db.ExecContext(ctx,
		"UPDATE registrations SET code_hash = $2, expires_at = $3, attempts = 0 WHERE id = $1", id, codeHash, expiresAt)
	return err
}

// RestoreCode возвращает прежний код. Попытки складываются: неудачное письмо не
// даёт перебирать код заново.
func (r *PostgresRegistrationRepository) RestoreCode(ctx context.Context, previous *domain.Registration, replacedBy []byte) error {
	_, err := r.db.ExecContext(ctx, `UPDATE registrations SET code_hash = $2, expires_at = $3, attempts = attempts + $4
		WHERE id = $1 AND code_hash = $5`,
		previous.ID, previous.CodeHash, previous.ExpiresAt, previous.Attempts, replacedBy)
	return err
}

const registrationColumns = "id, email, nickname, password_hash, code_hash, attempts, expires_at, guest_id"

func scanRegistration(row *sql.Row) (*domain.Registration, error) {
	reg := &domain.Registration{}
	err := row.Scan(&reg.ID, &reg.Email, &reg.Nickname, &reg.PasswordHash, &reg.CodeHash, &reg.Attempts, &reg.ExpiresAt, &reg.GuestID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, apperrors.ErrNotFound
	}
	return reg, err
}

// UseAttempt атомарно тратит одну попытку ввода кода и возвращает заявку.
// Attempts в ответе уже увеличен. Нет заявки: ErrNotFound.
func (r *PostgresRegistrationRepository) UseAttempt(ctx context.Context, id uuid.UUID, email string) (*domain.Registration, error) {
	return scanRegistration(r.db.QueryRowContext(ctx,
		"UPDATE registrations SET attempts = attempts + 1 WHERE id = $1 AND email = $2 RETURNING "+registrationColumns, id, email))
}

// Complete превращает заявку в аккаунт. Если за заявкой стоит гость, он
// становится аккаунтом с тем же id и статистикой.
func (r *PostgresRegistrationRepository) Complete(ctx context.Context, reg *domain.Registration) (*domain.User, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, "DELETE FROM registrations WHERE id = $1", reg.ID)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, apperrors.ErrNotFound // код уже использован параллельным запросом
	}

	var user *domain.User
	key := domain.NicknameKey(reg.Nickname)
	if reg.GuestID.Valid {
		user, err = scanUser(tx.QueryRowContext(ctx, `UPDATE users
			SET email = $2, password_hash = $3, nickname = $4, nickname_key = $5, is_guest = FALSE, updated_at = now()
			WHERE id = $1 AND is_guest RETURNING `+userColumns, reg.GuestID.UUID, reg.Email, reg.PasswordHash, reg.Nickname, key))
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return nil, err
		}
	}
	if user == nil {
		user, err = scanUser(tx.QueryRowContext(ctx, `INSERT INTO users (email, password_hash, nickname, nickname_key, is_guest)
			VALUES ($1, $2, $3, $4, FALSE) RETURNING `+userColumns, reg.Email, reg.PasswordHash, reg.Nickname, key))
		if err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM registrations WHERE email = $1", reg.Email); err != nil {
		return nil, err
	}
	return user, tx.Commit()
}
